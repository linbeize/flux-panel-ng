package engine

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"reflect"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"flux-panel-ng/internal/protocol"

	"github.com/xtaci/kcp-go/v5"
	"github.com/xtaci/smux"
	"golang.org/x/time/rate"
)

// UserspaceEngine implements pure-Go TCP/UDP port forwarding and TLS-encrypted
// relay tunnels with token-bucket rate limiting and per-rule byte counters.
type UserspaceEngine struct {
	mu       sync.Mutex
	runners  map[int64]*ruleRunner
	tlsCert  tls.Certificate
	certOnce sync.Once
	certErr  error
	pools    map[string]*muxPool // shared FEC mux session pools, keyed by tunnel exit + secret
}

type ruleRunner struct {
	rule       protocol.ForwardRule
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	inBytes     atomic.Uint64
	outBytes    atomic.Uint64
	activeConns atomic.Int64
	prevIn      uint64
	prevOut     uint64
	rrIndex    atomic.Uint64
	limiter    *rate.Limiter
	targets    []string
	secretHash [32]byte

	// mux mode (entry): shared session pool and the real destinations carried in stream headers
	pool       *muxPool
	poolKey    string
	muxTargets []string
	muxIndex   atomic.Uint64
}

// NewUserspaceEngine creates a pure-Go userspace forwarding engine.
func NewUserspaceEngine() *UserspaceEngine {
	return &UserspaceEngine{
		runners: make(map[int64]*ruleRunner),
	}
}

// Name returns "userspace".
func (e *UserspaceEngine) Name() string {
	return protocol.EngineUserspace
}

// Available always returns true for the pure-Go userspace engine.
func (e *UserspaceEngine) Available() (bool, string) {
	return true, "pure-Go userspace engine ready"
}

func (e *UserspaceEngine) getTLSCert() (tls.Certificate, error) {
	e.certOnce.Do(func() {
		priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			e.certErr = err
			return
		}
		serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
		tmpl := x509.Certificate{
			SerialNumber: serial,
			Subject:      pkix.Name{CommonName: "flux-panel-ng"},
			NotBefore:    time.Now().Add(-time.Hour),
			NotAfter:     time.Now().Add(3650 * 24 * time.Hour),
			KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}
		der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
		if err != nil {
			e.certErr = err
			return
		}
		e.tlsCert = tls.Certificate{
			Certificate: [][]byte{der},
			PrivateKey:  priv,
		}
	})
	return e.tlsCert, e.certErr
}

// Apply starts or replaces a forwarding rule.
func (e *UserspaceEngine) Apply(rule protocol.ForwardRule) error {
	targets := splitTargets(rule.TargetAddr)
	muxExit := rule.Mux && rule.Role == protocol.RoleExit
	if len(targets) == 0 && !muxExit {
		return fmt.Errorf("rule %d: empty target_addr", rule.ID)
	}
	var muxTargets []string
	if rule.Mux {
		if !rule.FECEnabled {
			return fmt.Errorf("rule %d: mux requires a FEC tunnel", rule.ID)
		}
		if rule.Role == protocol.RoleEntry {
			muxTargets = splitTargets(rule.MuxTarget)
			if len(muxTargets) == 0 {
				return fmt.Errorf("rule %d: mux entry has no mux_target", rule.ID)
			}
		}
	}

	e.mu.Lock()
	if old, exists := e.runners[rule.ID]; exists {
		if reflect.DeepEqual(old.rule, rule) {
			// Unchanged rule (e.g. the panel re-syncing after a restart): keep the running
			// listener and its live connections instead of resetting them.
			e.mu.Unlock()
			return nil
		}
		old.cancel()
		old.wg.Wait()
		e.releasePoolLocked(old)
		delete(e.runners, rule.ID)
	}

	ctx, cancel := context.WithCancel(context.Background())
	rr := &ruleRunner{
		rule:       rule,
		cancel:     cancel,
		targets:    targets,
		muxTargets: muxTargets,
	}
	if rule.TLSSecret != "" {
		rr.secretHash = sha256.Sum256([]byte(rule.TLSSecret))
	}
	if rule.SpeedLimitMbps > 0 {
		bytesPerSec := float64(rule.SpeedLimitMbps) * 125000.0
		burst := int(bytesPerSec)
		if burst < 64*1024 {
			burst = 64 * 1024
		}
		rr.limiter = rate.NewLimiter(rate.Limit(bytesPerSec), burst)
	}

	if rule.Mux && rule.Role == protocol.RoleEntry {
		rr.pool = e.acquirePoolLocked(rr)
	}

	if err := e.startRunner(ctx, rr); err != nil {
		cancel()
		rr.wg.Wait()
		e.releasePoolLocked(rr)
		e.mu.Unlock()
		return err
	}

	e.runners[rule.ID] = rr
	e.mu.Unlock()
	return nil
}

// Delete stops and removes a forwarding rule.
func (e *UserspaceEngine) Delete(ruleID int64) error {
	e.mu.Lock()
	rr, exists := e.runners[ruleID]
	if exists {
		delete(e.runners, ruleID)
	}
	e.mu.Unlock()
	if exists {
		rr.cancel()
		rr.wg.Wait()
		e.mu.Lock()
		e.releasePoolLocked(rr)
		e.mu.Unlock()
	}
	return nil
}

// Sync reconciles active rules with the supplied slice.
func (e *UserspaceEngine) Sync(rules []protocol.ForwardRule) error {
	wanted := make(map[int64]protocol.ForwardRule, len(rules))
	for _, r := range rules {
		wanted[r.ID] = r
	}

	e.mu.Lock()
	var toStop []*ruleRunner
	for id, rr := range e.runners {
		if _, ok := wanted[id]; !ok {
			delete(e.runners, id)
			toStop = append(toStop, rr)
		}
	}
	e.mu.Unlock()

	for _, rr := range toStop {
		rr.cancel()
		rr.wg.Wait()
		e.mu.Lock()
		e.releasePoolLocked(rr)
		e.mu.Unlock()
	}

	var firstErr error
	for _, r := range rules {
		if err := e.Apply(r); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// CollectStats returns incremental per-rule byte counts since the previous call.
func (e *UserspaceEngine) CollectStats() (map[int64]TrafficDelta, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	deltas := make(map[int64]TrafficDelta)
	for id, rr := range e.runners {
		inNow := rr.inBytes.Load()
		outNow := rr.outBytes.Load()
		var d TrafficDelta
		if inNow >= rr.prevIn {
			d.InBytes = inNow - rr.prevIn
		} else {
			d.InBytes = inNow
		}
		if outNow >= rr.prevOut {
			d.OutBytes = outNow - rr.prevOut
		} else {
			d.OutBytes = outNow
		}
		rr.prevIn = inNow
		rr.prevOut = outNow
		conns := int(rr.activeConns.Load())
		if conns < 0 {
			conns = 0
		}
		d.ActiveConns = conns
		if d.InBytes > 0 || d.OutBytes > 0 || d.ActiveConns > 0 {
			deltas[id] = d
		}
	}
	return deltas, nil
}

// Close stops all running forwarders.
func (e *UserspaceEngine) Close() error {
	return e.Sync(nil)
}

func listenBindAddrs(listenAddr string, port int) (primary, fallback string) {
	addr := strings.Trim(strings.TrimSpace(listenAddr), "[]")
	if addr == "" || addr == "0.0.0.0" || addr == "::" {
		return fmt.Sprintf(":%d", port), fmt.Sprintf("0.0.0.0:%d", port)
	}
	return net.JoinHostPort(addr, fmt.Sprintf("%d", port)), ""
}

func (e *UserspaceEngine) startRunner(ctx context.Context, rr *ruleRunner) error {
	bindAddr, fallbackAddr := listenBindAddrs(rr.rule.ListenAddr, rr.rule.InPort)

	if rr.rule.TunnelType == protocol.TunnelTypeTLSTunnel && rr.rule.Role == protocol.RoleExit {
		return e.startTunnelExit(ctx, rr, bindAddr, fallbackAddr)
	}

	proto := strings.ToLower(strings.TrimSpace(rr.rule.Protocol))
	if proto == "" {
		proto = "tcp"
	}

	wantTCP := proto == "tcp" || proto == "both"
	wantUDP := proto == "udp" || proto == "both"

	if wantTCP {
		ln, err := net.Listen("tcp", bindAddr)
		if err != nil && fallbackAddr != "" {
			ln, err = net.Listen("tcp", fallbackAddr)
		}
		if err != nil {
			return fmt.Errorf("listen tcp %s: %w", bindAddr, err)
		}
		rr.wg.Add(1)
		go e.serveTCP(ctx, rr, ln)
	}
	if wantUDP {
		pc, err := net.ListenPacket("udp", bindAddr)
		if err != nil && fallbackAddr != "" {
			pc, err = net.ListenPacket("udp", fallbackAddr)
		}
		if err != nil {
			return fmt.Errorf("listen udp %s: %w", bindAddr, err)
		}
		rr.wg.Add(1)
		go e.serveUDP(ctx, rr, pc)
	}
	return nil
}

func (e *UserspaceEngine) serveTCP(ctx context.Context, rr *ruleRunner, ln net.Listener) {
	defer rr.wg.Done()
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	for {
		clientConn, err := ln.Accept()
		if err != nil {
			return
		}
		rr.wg.Add(1)
		go func(c net.Conn) {
			defer rr.wg.Done()
			defer c.Close()

			target := rr.nextTarget()
			var upstream net.Conn
			var dialErr error

			if rr.rule.TunnelType == protocol.TunnelTypeTLSTunnel && rr.rule.Role == protocol.RoleEntry {
				upstream, dialErr = dialTunnelUpstream(ctx, target, rr, 'T')
			} else {
				dialer := &net.Dialer{Timeout: 8 * time.Second}
				upstream, dialErr = dialer.DialContext(ctx, "tcp", target)
			}
			if dialErr != nil {
				return
			}
			defer upstream.Close()

			connCtx, cancelConn := context.WithCancel(ctx)
			defer cancelConn()
			go func() {
				<-connCtx.Done()
				_ = c.Close()
				_ = upstream.Close()
			}()

			rr.activeConns.Add(1)
			defer rr.activeConns.Add(-1)
			relayBidirectional(connCtx, c, upstream, &rr.inBytes, &rr.outBytes, rr.limiter)
		}(clientConn)
	}
}

func fecShardCounts(rule protocol.ForwardRule) (int, int) {
	data := rule.FECDataShards
	parity := rule.FECParityShards
	if data <= 0 {
		data = 10
	}
	if parity <= 0 {
		parity = 3
	}
	return data, parity
}

func tuneKCPSession(sess *kcp.UDPSession) {
	sess.SetStreamMode(true)
	sess.SetWriteDelay(false)
	sess.SetNoDelay(1, 10, 2, 1)
	sess.SetWindowSize(256, 256)
	sess.SetACKNoDelay(true)
}

func fecBlockCrypt(rr *ruleRunner) (kcp.BlockCrypt, error) {
	if !rr.rule.FECEncrypt {
		return nil, nil
	}
	return kcp.NewAESBlockCrypt(rr.secretHash[:])
}

func (e *UserspaceEngine) startTunnelExit(ctx context.Context, rr *ruleRunner, bindAddr, fallbackAddr string) error {
	var ln net.Listener
	var err error
	if rr.rule.FECEnabled {
		block, bErr := fecBlockCrypt(rr)
		if bErr != nil {
			return fmt.Errorf("init fec cipher: %w", bErr)
		}
		dataShards, parityShards := fecShardCounts(rr.rule)
		ln, err = kcp.ListenWithOptions(bindAddr, block, dataShards, parityShards)
		if err != nil && fallbackAddr != "" {
			ln, err = kcp.ListenWithOptions(fallbackAddr, block, dataShards, parityShards)
		}
		if err != nil {
			return fmt.Errorf("listen kcp+fec %s: %w", bindAddr, err)
		}
	} else {
		cert, cErr := e.getTLSCert()
		if cErr != nil {
			return fmt.Errorf("generate tls cert: %w", cErr)
		}
		tlsCfg := &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}
		ln, err = tls.Listen("tcp", bindAddr, tlsCfg)
		if err != nil && fallbackAddr != "" {
			ln, err = tls.Listen("tcp", fallbackAddr, tlsCfg)
		}
		if err != nil {
			return fmt.Errorf("listen tls %s: %w", bindAddr, err)
		}
	}

	rr.wg.Add(1)
	go func() {
		defer rr.wg.Done()
		go func() {
			<-ctx.Done()
			_ = ln.Close()
		}()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			if sess, ok := conn.(*kcp.UDPSession); ok {
				tuneKCPSession(sess)
			}
			if rr.rule.Mux {
				rr.wg.Add(1)
				go func(c net.Conn) {
					defer rr.wg.Done()
					e.serveMuxSession(ctx, rr, c)
				}(conn)
				continue
			}
			rr.wg.Add(1)
			go func(c net.Conn) {
				defer rr.wg.Done()
				defer c.Close()
				_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
				var header [33]byte
				if _, err := io.ReadFull(c, header[:]); err != nil {
					return
				}
				_ = c.SetReadDeadline(time.Time{})
				if subtle.ConstantTimeCompare(header[:32], rr.secretHash[:]) != 1 {
					return
				}
				kind := header[32]
				if kind == 'P' { // latency probe: echo one byte straight back, no upstream dial
					_, _ = c.Write([]byte{'P'})
					time.Sleep(50 * time.Millisecond) // let the reply flush before the deferred Close
					return
				}
				target := rr.nextTarget()
				if kind == 'U' {
					e.handleTLSExitUDP(ctx, rr, c, target)
					return
				}
				dialer := &net.Dialer{Timeout: 8 * time.Second}
				upstream, err := dialer.DialContext(ctx, "tcp", target)
				if err != nil {
					return
				}
				defer upstream.Close()

				connCtx, cancelConn := context.WithCancel(ctx)
				defer cancelConn()
				go func() {
					<-connCtx.Done()
					_ = c.Close()
					_ = upstream.Close()
				}()

				rr.activeConns.Add(1)
				defer rr.activeConns.Add(-1)
				relayBidirectional(connCtx, c, upstream, &rr.inBytes, &rr.outBytes, rr.limiter)
			}(conn)
		}
	}()
	return nil
}

func (e *UserspaceEngine) handleTLSExitUDP(ctx context.Context, rr *ruleRunner, tunnelConn net.Conn, target string) {
	uConn, err := net.DialTimeout("udp", target, 5*time.Second)
	if err != nil {
		return
	}
	defer uConn.Close()

	connCtx, cancelConn := context.WithCancel(ctx)
	defer cancelConn()
	go func() {
		<-connCtx.Done()
		_ = tunnelConn.Close()
		_ = uConn.Close()
	}()

	var wg sync.WaitGroup
	wg.Add(2)

	// Tunnel -> UDP target
	go func() {
		defer wg.Done()
		var lenBuf [2]byte
		buf := make([]byte, 65535)
		for {
			if _, err := io.ReadFull(tunnelConn, lenBuf[:]); err != nil {
				_ = uConn.Close()
				return
			}
			n := int(binary.BigEndian.Uint16(lenBuf[:]))
			if n == 0 || n > len(buf) {
				_ = uConn.Close()
				return
			}
			if _, err := io.ReadFull(tunnelConn, buf[:n]); err != nil {
				_ = uConn.Close()
				return
			}
			if err := waitLimit(ctx, rr.limiter, n); err != nil {
				return
			}
			written, err := uConn.Write(buf[:n])
			if err != nil {
				return
			}
			rr.inBytes.Add(uint64(written))
		}
	}()

	// UDP target -> Tunnel
	go func() {
		defer wg.Done()
		buf := make([]byte, 65535)
		var frame [2 + 65535]byte
		for {
			_ = uConn.SetReadDeadline(time.Now().Add(60 * time.Second))
			n, err := uConn.Read(buf)
			if err != nil {
				_ = tunnelConn.Close()
				return
			}
			if err := waitLimit(ctx, rr.limiter, n); err != nil {
				return
			}
			binary.BigEndian.PutUint16(frame[:2], uint16(n))
			copy(frame[2:2+n], buf[:n])
			if _, err := tunnelConn.Write(frame[:2+n]); err != nil {
				return
			}
			rr.outBytes.Add(uint64(n))
		}
	}()

	wg.Wait()
}

func (e *UserspaceEngine) serveUDP(ctx context.Context, rr *ruleRunner, pc net.PacketConn) {
	defer rr.wg.Done()
	go func() {
		<-ctx.Done()
		_ = pc.Close()
	}()

	type udpSession struct {
		upstream   net.Conn
		lastActive atomic.Int64
	}

	var mu sync.Mutex
	sessions := make(map[string]*udpSession)

	// Reap idle UDP sessions every 20s
	rr.wg.Add(1)
	go func() {
		defer rr.wg.Done()
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				mu.Lock()
				for k, s := range sessions {
					_ = s.upstream.Close()
					delete(sessions, k)
				}
				mu.Unlock()
				return
			case <-ticker.C:
				cutoff := time.Now().Add(-60 * time.Second).UnixNano()
				mu.Lock()
				for k, s := range sessions {
					if s.lastActive.Load() < cutoff {
						_ = s.upstream.Close()
						delete(sessions, k)
					}
				}
				mu.Unlock()
			}
		}
	}()

	buf := make([]byte, 65535)
	for {
		n, clientAddr, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		if err := waitLimit(ctx, rr.limiter, n); err != nil {
			return
		}
		key := clientAddr.String()

		mu.Lock()
		sess, ok := sessions[key]
		if !ok {
			target := rr.nextTarget()
			var up net.Conn
			var dialErr error
			if rr.rule.TunnelType == protocol.TunnelTypeTLSTunnel && rr.rule.Role == protocol.RoleEntry {
				up, dialErr = dialTunnelUpstream(ctx, target, rr, 'U')
			} else {
				up, dialErr = net.DialTimeout("udp", target, 5*time.Second)
			}
			if dialErr != nil {
				mu.Unlock()
				continue
			}
			sess = &udpSession{upstream: up}
			sess.lastActive.Store(time.Now().UnixNano())
			sessions[key] = sess

			rr.wg.Add(1)
			rr.activeConns.Add(1)
			go func(cAddr net.Addr, sKey string, s *udpSession) {
				defer rr.activeConns.Add(-1)
				defer rr.wg.Done()
				defer func() {
					mu.Lock()
					if cur, exists := sessions[sKey]; exists && cur == s {
						delete(sessions, sKey)
					}
					mu.Unlock()
					_ = s.upstream.Close()
				}()

				rBuf := make([]byte, 65535)
				isTLS := rr.rule.TunnelType == protocol.TunnelTypeTLSTunnel && rr.rule.Role == protocol.RoleEntry
				var lenBuf [2]byte
				for {
					_ = s.upstream.SetReadDeadline(time.Now().Add(65 * time.Second))
					var rn int
					var rErr error
					if isTLS {
						if _, rErr = io.ReadFull(s.upstream, lenBuf[:]); rErr != nil {
							return
						}
						rn = int(binary.BigEndian.Uint16(lenBuf[:]))
						if rn == 0 || rn > len(rBuf) {
							return
						}
						_, rErr = io.ReadFull(s.upstream, rBuf[:rn])
					} else {
						rn, rErr = s.upstream.Read(rBuf)
					}
					if rErr != nil {
						return
					}
					if err := waitLimit(ctx, rr.limiter, rn); err != nil {
						return
					}
					s.lastActive.Store(time.Now().UnixNano())
					if _, wErr := pc.WriteTo(rBuf[:rn], cAddr); wErr != nil {
						return
					}
					rr.outBytes.Add(uint64(rn))
				}
			}(clientAddr, key, sess)
		}
		mu.Unlock()

		sess.lastActive.Store(time.Now().UnixNano())
		if rr.rule.TunnelType == protocol.TunnelTypeTLSTunnel && rr.rule.Role == protocol.RoleEntry {
			var frame [2]byte
			binary.BigEndian.PutUint16(frame[:], uint16(n))
			if _, wErr := sess.upstream.Write(append(frame[:], buf[:n]...)); wErr == nil {
				rr.inBytes.Add(uint64(n))
			}
		} else {
			if _, wErr := sess.upstream.Write(buf[:n]); wErr == nil {
				rr.inBytes.Add(uint64(n))
			}
		}
	}
}

func dialTunnelUpstream(ctx context.Context, target string, rr *ruleRunner, kind byte) (net.Conn, error) {
	if rr.rule.Mux {
		return rr.dialMux(kind)
	}
	if rr.rule.FECEnabled {
		block, err := fecBlockCrypt(rr)
		if err != nil {
			return nil, err
		}
		dataShards, parityShards := fecShardCounts(rr.rule)
		sess, err := kcp.DialWithOptions(target, block, dataShards, parityShards)
		if err != nil {
			return nil, err
		}
		tuneKCPSession(sess)
		var header [33]byte
		copy(header[:32], rr.secretHash[:])
		header[32] = kind
		if _, err := sess.Write(header[:]); err != nil {
			_ = sess.Close()
			return nil, err
		}
		return sess, nil
	}
	return dialTLSUpstream(ctx, target, rr.rule.TLSServerName, rr.secretHash, kind)
}

func dialTLSUpstream(ctx context.Context, target, serverName string, secretHash [32]byte, kind byte) (net.Conn, error) {
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 8 * time.Second},
		Config: &tls.Config{
			InsecureSkipVerify: true,
			ServerName:         serverName,
			MinVersion:         tls.VersionTLS12,
		},
	}
	conn, err := dialer.DialContext(ctx, "tcp", target)
	if err != nil {
		return nil, err
	}
	var header [33]byte
	copy(header[:32], secretHash[:])
	header[32] = kind
	if _, err := conn.Write(header[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// kcpIdleTimeout bounds how long a relayed connection that rides a KCP session may carry
// no data in either direction. kcp-go has no FIN and no keepalive: when one side closes
// (or vanishes) the peer's session is never told, so without this the peer would keep its
// session -- and the TCP connection to the real target -- open forever.
// Override with FLUX_KCP_IDLE_TIMEOUT (a Go duration such as "30m"; "0" disables).
var kcpIdleTimeout = func() time.Duration {
	if v := strings.TrimSpace(os.Getenv("FLUX_KCP_IDLE_TIMEOUT")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return 10 * time.Minute
}()

func isKCPConn(c net.Conn) bool {
	_, ok := c.(*kcp.UDPSession)
	return ok
}

func relayBidirectional(ctx context.Context, client, upstream net.Conn, inCounter, outCounter *atomic.Uint64, limiter *rate.Limiter) {
	idle := time.Duration(0)
	if isKCPConn(client) || isKCPConn(upstream) {
		idle = kcpIdleTimeout
	}
	relayBidirectionalIdle(ctx, client, upstream, inCounter, outCounter, limiter, idle)
}

// relayBidirectionalIdle copies in both directions until both finish. If idle > 0 and no
// bytes move in either direction for that long, both connections are closed.
func relayBidirectionalIdle(ctx context.Context, client, upstream net.Conn, inCounter, outCounter *atomic.Uint64, limiter *rate.Limiter, idle time.Duration) {
	var wg sync.WaitGroup
	wg.Add(2)

	var lastActive atomic.Int64
	lastActive.Store(time.Now().UnixNano())

	closeBoth := func() {
		_ = client.Close()
		_ = upstream.Close()
	}
	// With smux/KCP a half-closed relay could otherwise wait for the other side forever.
	bounded := isMuxStream(client) || isMuxStream(upstream) || isKCPConn(client) || isKCPConn(upstream)
	var graceTimer *time.Timer
	var graceOnce sync.Once

	copyStream := func(dst, src net.Conn, counter *atomic.Uint64) {
		defer wg.Done()
		if bounded {
			defer graceOnce.Do(func() { graceTimer = time.AfterFunc(halfCloseGrace, closeBoth) })
		}
		buf := make([]byte, 32*1024)
		for {
			nr, rErr := src.Read(buf)
			if nr > 0 {
				lastActive.Store(time.Now().UnixNano())
				if err := waitLimit(ctx, limiter, nr); err != nil {
					return
				}
				nw, wErr := dst.Write(buf[:nr])
				if nw > 0 {
					counter.Add(uint64(nw))
				}
				if wErr != nil {
					return
				}
			}
			if rErr != nil {
				if tcpDst, ok := dst.(*net.TCPConn); ok {
					_ = tcpDst.CloseWrite()
				} else if s, ok := dst.(*smux.Stream); ok {
					_ = s.CloseWrite()
				}
				return
			}
		}
	}

	done := make(chan struct{})
	if idle > 0 {
		go func() {
			tick := idle / 4
			if tick > 30*time.Second {
				tick = 30 * time.Second
			}
			if tick < 20*time.Millisecond {
				tick = 20 * time.Millisecond
			}
			t := time.NewTicker(tick)
			defer t.Stop()
			for {
				select {
				case <-done:
					return
				case <-t.C:
					if time.Since(time.Unix(0, lastActive.Load())) > idle {
						_ = client.Close()
						_ = upstream.Close()
						return
					}
				}
			}
		}()
	}

	go copyStream(upstream, client, inCounter)
	go copyStream(client, upstream, outCounter)
	wg.Wait()
	close(done)
	if graceTimer != nil {
		graceTimer.Stop()
	}
}

func waitLimit(ctx context.Context, limiter *rate.Limiter, n int) error {
	if limiter == nil || n <= 0 {
		return nil
	}
	burst := limiter.Burst()
	for remaining := n; remaining > 0; {
		chunk := remaining
		if chunk > burst {
			chunk = burst
		}
		if err := limiter.WaitN(ctx, chunk); err != nil {
			return err
		}
		remaining -= chunk
	}
	return nil
}

func (rr *ruleRunner) nextTarget() string {
	idx := rr.rrIndex.Add(1) - 1
	return rr.targets[idx%uint64(len(rr.targets))]
}

func splitTargets(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// ProbeTunnel measures the round-trip time of a FEC tunnel entry rule by sending a
// probe through the tunnel itself (same KCP+FEC session setup, same secret) and
// waiting for the exit node to echo it back.
func (e *UserspaceEngine) ProbeTunnel(ruleID int64, timeout time.Duration) (float64, error) {
	e.mu.Lock()
	rr, ok := e.runners[ruleID]
	e.mu.Unlock()
	if !ok {
		return 0, fmt.Errorf("rule #%d is not running on this node", ruleID)
	}
	if rr.rule.Mux && rr.rule.Role == protocol.RoleEntry && rr.pool != nil {
		s, err := rr.pool.pick()
		if err != nil {
			return 0, err
		}
		return muxProbe(s, timeout)
	}
	if rr.rule.TunnelType != protocol.TunnelTypeTLSTunnel || rr.rule.Role != protocol.RoleEntry || !rr.rule.FECEnabled || len(rr.targets) == 0 {
		return 0, errors.New("rule is not a FEC tunnel entry")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	start := time.Now()
	conn, err := dialTunnelUpstream(ctx, rr.targets[0], rr, 'P')
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	var reply [1]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		return 0, fmt.Errorf("no reply from exit through tunnel (UDP blocked, or the exit agent needs upgrading): %w", err)
	}
	return float64(time.Since(start).Microseconds()) / 1000.0, nil
}
