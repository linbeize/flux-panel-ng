package engine

import (
	"context"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/xtaci/kcp-go/v5"
	"github.com/xtaci/smux"
)

// FEC tunnel multiplexing.
//
// A FEC tunnel used to open one raw KCP session per proxied connection. kcp-go has no FIN
// and no keepalive, so when the entry side closed, the exit side never learned about it and
// held its TCP connection to the real target open forever. In mux mode one KCP session
// (authenticated once with the tunnel secret) carries many smux streams instead:
//
//	KCP session:  [sha256(secret) 32B]['M']  then an smux session
//	smux stream:  [kind 1B]['T' tcp | 'U' udp | 'P' probe][target length 2B BE][target]
//
// smux provides explicit per-stream close frames (so releases are immediate) and session
// keepalive (so a vanished peer is detected within muxKeepAliveTimeout). Because the target
// travels in the stream header, one exit listener serves every forwarding rule of a tunnel.
const (
	muxMagic            = 'M'
	muxMaxSessions      = 4  // KCP sessions per tunnel on the entry side (limits head-of-line blocking)
	muxStreamsPerSess   = 24 // open a further session once the least-loaded one carries this many streams


	muxProbeTimeout     = 3 * time.Second
	muxHeaderTimeout    = 10 * time.Second
	muxMaxTargetLen     = 1024
	// halfCloseGrace bounds how long a relay stays open after one direction has finished
	// while the other has not (only applied to mux/KCP relays).
	halfCloseGrace = 30 * time.Second
)

func muxConfig() *smux.Config {
	c := smux.DefaultConfig()
	c.Version = 2
	c.KeepAliveInterval = muxKeepAliveEvery
	c.KeepAliveTimeout = muxKeepAliveTimeout
	// smux v2 flow-controls every stream with MaxStreamBuffer; the default 64 KiB would cap a
	// single stream at ~window/RTT (about 4 Mbit/s on a 130 ms path).
	c.MaxStreamBuffer = 2 << 20
	c.MaxReceiveBuffer = 16 << 20
	return c
}

func writeMuxHeader(w io.Writer, kind byte, target string) error {
	if len(target) > muxMaxTargetLen {
		return errors.New("mux target too long")
	}
	buf := make([]byte, 3+len(target))
	buf[0] = kind
	binary.BigEndian.PutUint16(buf[1:3], uint16(len(target)))
	copy(buf[3:], target)
	_, err := w.Write(buf)
	return err
}

func readMuxHeader(r io.Reader) (byte, string, error) {
	var h [3]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, "", err
	}
	n := int(binary.BigEndian.Uint16(h[1:3]))
	if n > muxMaxTargetLen {
		return 0, "", errors.New("mux target too long")
	}
	target := ""
	if n > 0 {
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return 0, "", err
		}
		target = string(b)
	}
	return h[0], target, nil
}

// ---------------------------------------------------------------- entry side: session pool

// muxPool owns the smux sessions an entry node keeps open towards one tunnel exit. It is
// shared by every forwarding rule of that tunnel on this node.
type muxPool struct {
	mu       sync.Mutex
	sessions []*smux.Session
	refs     int
	dial     func() (*smux.Session, error)
}

func (p *muxPool) prune() {
	alive := p.sessions[:0]
	for _, s := range p.sessions {
		if !s.IsClosed() {
			alive = append(alive, s)
		}
	}
	p.sessions = alive
}

func (p *muxPool) pick() (*smux.Session, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prune()
	var best *smux.Session
	for _, s := range p.sessions {
		if best == nil || s.NumStreams() < best.NumStreams() {
			best = s
		}
	}
	if best == nil || (best.NumStreams() >= muxStreamsPerSess && len(p.sessions) < muxMaxSessions) {
		ns, err := p.dial()
		if err != nil {
			if best == nil {
				return nil, err
			}
			return best, nil // keep using the busy session rather than failing
		}
		p.sessions = append(p.sessions, ns)
		best = ns
	}
	return best, nil
}

// open returns a fresh stream, (re)establishing a session if needed.
func (p *muxPool) open() (*smux.Stream, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		s, err := p.pick()
		if err != nil {
			return nil, err
		}
		st, err := s.OpenStream()
		if err == nil {
			return st, nil
		}
		lastErr = err
		_ = s.Close() // stale session: drop it and retry once on a new one
	}
	return nil, lastErr
}

func (p *muxPool) closeAll() {
	p.mu.Lock()
	for _, s := range p.sessions {
		_ = s.Close()
	}
	p.sessions = nil
	p.mu.Unlock()
}

func (p *muxPool) sessionCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prune()
	return len(p.sessions)
}

// dialMuxSession opens a KCP+FEC session to the exit, authenticates it, wraps it in smux and
// verifies liveness with a probe stream so that an unreachable (or too old) exit fails fast.
func dialMuxSession(rr *ruleRunner, exitAddr string) (*smux.Session, error) {
	block, err := fecBlockCrypt(rr)
	if err != nil {
		return nil, err
	}
	data, parity := fecShardCounts(rr.rule)
	conn, err := kcp.DialWithOptions(exitAddr, block, data, parity)
	if err != nil {
		return nil, err
	}
	tuneKCPSession(conn)
	var hdr [33]byte
	copy(hdr[:32], rr.secretHash[:])
	hdr[32] = muxMagic
	if _, err := conn.Write(hdr[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	ms, err := smux.Client(conn, muxConfig())
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if _, err := muxProbe(ms, muxProbeTimeout); err != nil {
		_ = ms.Close()
		return nil, fmt.Errorf("exit %s did not answer the mux probe (unreachable, wrong secret, or exit agent too old): %w", exitAddr, err)
	}
	return ms, nil
}

// muxProbe round-trips one byte through the exit and returns the RTT in milliseconds.
func muxProbe(ms *smux.Session, timeout time.Duration) (float64, error) {
	st, err := ms.OpenStream()
	if err != nil {
		return 0, err
	}
	defer st.Close()
	_ = st.SetDeadline(time.Now().Add(timeout))
	start := time.Now()
	if err := writeMuxHeader(st, 'P', ""); err != nil {
		return 0, err
	}
	var reply [1]byte
	if _, err := io.ReadFull(st, reply[:]); err != nil {
		return 0, err
	}
	return float64(time.Since(start).Microseconds()) / 1000.0, nil
}

// dialMux opens a stream to the exit for one proxied TCP connection or UDP session.
func (rr *ruleRunner) dialMux(kind byte) (net.Conn, error) {
	if rr.pool == nil {
		return nil, errors.New("mux rule has no session pool")
	}
	st, err := rr.pool.open()
	if err != nil {
		return nil, err
	}
	target := ""
	if kind != 'P' {
		target = rr.nextMuxTarget()
	}
	if err := writeMuxHeader(st, kind, target); err != nil {
		_ = st.Close()
		return nil, err
	}
	return st, nil
}

func (rr *ruleRunner) nextMuxTarget() string {
	idx := rr.muxIndex.Add(1) - 1
	return rr.muxTargets[idx%uint64(len(rr.muxTargets))]
}

func poolKey(rr *ruleRunner) string {
	data, parity := fecShardCounts(rr.rule)
	return fmt.Sprintf("%s|%x|%d+%d|%t", rr.targets[0], rr.secretHash, data, parity, rr.rule.FECEncrypt)
}

// acquirePool returns the shared pool for rr's tunnel; caller holds e.mu.
func (e *UserspaceEngine) acquirePoolLocked(rr *ruleRunner) *muxPool {
	key := poolKey(rr)
	if e.pools == nil {
		e.pools = make(map[string]*muxPool)
	}
	p, ok := e.pools[key]
	if !ok {
		exit := rr.targets[0]
		p = &muxPool{dial: func() (*smux.Session, error) { return dialMuxSession(rr, exit) }}
		e.pools[key] = p
	}
	p.refs++
	rr.poolKey = key
	return p
}

// releasePoolLocked drops rr's reference; the last user closes the sessions. Caller holds e.mu.
func (e *UserspaceEngine) releasePoolLocked(rr *ruleRunner) {
	if rr.pool == nil {
		return
	}
	p := rr.pool
	rr.pool = nil
	p.refs--
	if p.refs <= 0 {
		p.closeAll()
		delete(e.pools, rr.poolKey)
	}
}

// ---------------------------------------------------------------- exit side

// serveMuxSession authenticates one incoming KCP session and serves its streams.
func (e *UserspaceEngine) serveMuxSession(ctx context.Context, rr *ruleRunner, conn net.Conn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(muxHeaderTimeout))
	var hdr [33]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	if subtle.ConstantTimeCompare(hdr[:32], rr.secretHash[:]) != 1 || hdr[32] != muxMagic {
		return
	}
	ms, err := smux.Server(conn, muxConfig())
	if err != nil {
		return
	}
	defer ms.Close()
	go func() {
		select {
		case <-ctx.Done():
			_ = ms.Close()
		case <-ms.CloseChan():
		}
	}()
	for {
		st, err := ms.AcceptStream()
		if err != nil {
			return
		}
		rr.wg.Add(1)
		go func() {
			defer rr.wg.Done()
			e.handleMuxStream(ctx, rr, st)
		}()
	}
}

func (e *UserspaceEngine) handleMuxStream(ctx context.Context, rr *ruleRunner, st *smux.Stream) {
	defer st.Close()
	_ = st.SetReadDeadline(time.Now().Add(muxHeaderTimeout))
	kind, target, err := readMuxHeader(st)
	if err != nil {
		return
	}
	_ = st.SetReadDeadline(time.Time{})

	if kind == 'P' {
		_, _ = st.Write([]byte{'P'})
		return
	}
	if host, port, err := net.SplitHostPort(target); err != nil || host == "" {
		return
	} else if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 {
		return
	}
	switch kind {
	case 'U':
		e.handleTLSExitUDP(ctx, rr, st, target)
	case 'T':
		dialer := &net.Dialer{Timeout: 8 * time.Second}
		upstream, err := dialer.DialContext(ctx, "tcp", target)
		if err != nil {
			return
		}
		defer upstream.Close()
		rr.activeConns.Add(1)
		defer rr.activeConns.Add(-1)
		relayBidirectional(ctx, st, upstream, &rr.inBytes, &rr.outBytes, rr.limiter)
	}
}

func isMuxStream(c net.Conn) bool {
	_, ok := c.(*smux.Stream)
	return ok
}

// Keepalive tuning (vars so tests can shorten them). KCP has no liveness of its own, so a dead
// session is only noticed through these NOP frames.
var (
	muxKeepAliveEvery   = 5 * time.Second
	muxKeepAliveTimeout = 15 * time.Second
)
