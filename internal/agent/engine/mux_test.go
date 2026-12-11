package engine

import (
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"flux-panel-ng/internal/protocol"
)

// muxRules builds the shared exit rule and one entry rule for a mux tunnel.
func muxExit(id int64, port int, secret string) protocol.ForwardRule {
	return protocol.ForwardRule{
		ID: id, Name: "mux-exit", Engine: protocol.EngineUserspace, Protocol: "both",
		TunnelType: protocol.TunnelTypeTLSTunnel, Role: protocol.RoleExit, ListenAddr: "127.0.0.1",
		InPort: port, TLSSecret: secret, FECEnabled: true, FECDataShards: 10, FECParityShards: 3,
		Mux: true,
	}
}

func muxEntry(id int64, proto string, in int, exitPort int, realTarget, secret string) protocol.ForwardRule {
	return protocol.ForwardRule{
		ID: id, Name: "mux-entry", Engine: protocol.EngineUserspace, Protocol: proto,
		TunnelType: protocol.TunnelTypeTLSTunnel, Role: protocol.RoleEntry, ListenAddr: "127.0.0.1",
		InPort: in, TargetAddr: fmt.Sprintf("127.0.0.1:%d", exitPort), MuxTarget: realTarget,
		TLSSecret: secret, FECEnabled: true, FECDataShards: 10, FECParityShards: 3, Mux: true,
	}
}

func echoOnce(t *testing.T, addr, msg string) {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte(msg)); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, len(msg))
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != msg {
		t.Fatalf("echo mismatch via %s: got %q err=%v", addr, buf, err)
	}
}

// Two rules of the same tunnel share ONE exit port and ONE KCP session.
func TestMuxTwoRulesShareOneExitPortAndSession(t *testing.T) {
	tgtA, stopA := startTCPEchoServer(t)
	defer stopA()
	tgtB, stopB := startTCPEchoServer(t)
	defer stopB()

	eng := NewUserspaceEngine()
	defer eng.Close()
	exitPort := reserveFreeUDPPort(t)
	inA, inB := reserveFreeTCPPort(t), reserveFreeTCPPort(t)
	const secret = "mux-secret"

	for _, r := range []protocol.ForwardRule{
		muxExit(-900, exitPort, secret),
		muxEntry(901, "tcp", inA, exitPort, tgtA, secret),
		muxEntry(902, "tcp", inB, exitPort, tgtB, secret),
	} {
		if err := eng.Apply(r); err != nil {
			t.Fatalf("apply %d: %v", r.ID, err)
		}
	}
	echoOnce(t, fmt.Sprintf("127.0.0.1:%d", inA), "to-target-A")
	echoOnce(t, fmt.Sprintf("127.0.0.1:%d", inB), "to-target-B")

	eng.mu.Lock()
	pools := len(eng.pools)
	var sessions int
	for _, p := range eng.pools {
		sessions = p.sessionCount()
	}
	eng.mu.Unlock()
	if pools != 1 || sessions != 1 {
		t.Fatalf("expected 1 shared pool with 1 KCP session, got pools=%d sessions=%d", pools, sessions)
	}

	// Removing both entry rules releases the pool.
	_ = eng.Delete(901)
	_ = eng.Delete(902)
	eng.mu.Lock()
	left := len(eng.pools)
	eng.mu.Unlock()
	if left != 0 {
		t.Fatalf("pool not released after the last rule was deleted (%d left)", left)
	}
}

// The bug that motivated mux: when the player disconnects the exit must release its TCP
// connection to the real target promptly -- with the idle timeout disabled.
func TestMuxClientCloseReleasesTargetImmediately(t *testing.T) {
	old := kcpIdleTimeout
	kcpIdleTimeout = 0
	defer func() { kcpIdleTimeout = old }()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	closed := make(chan struct{}, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = io.Copy(io.Discard, c)
		closed <- struct{}{}
	}()

	eng := NewUserspaceEngine()
	defer eng.Close()
	exitPort := reserveFreeUDPPort(t)
	in := reserveFreeTCPPort(t)
	if err := eng.Apply(muxExit(-910, exitPort, "s")); err != nil {
		t.Fatal(err)
	}
	if err := eng.Apply(muxEntry(911, "tcp", in, exitPort, ln.Addr().String(), "s")); err != nil {
		t.Fatal(err)
	}

	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", in), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.Write([]byte("hello"))
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	_ = c.Close()

	select {
	case <-closed:
		if d := time.Since(start); d > 3*time.Second {
			t.Fatalf("target connection released too slowly: %v", d)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("exit never released its connection to the target after the client left (leak)")
	}
}

func TestMuxUDPForwarding(t *testing.T) {
	tgt, stop := startUDPEchoServer(t)
	defer stop()

	eng := NewUserspaceEngine()
	defer eng.Close()
	exitPort := reserveFreeUDPPort(t)
	in := reserveFreeUDPPort(t)
	if err := eng.Apply(muxExit(-920, exitPort, "s")); err != nil {
		t.Fatal(err)
	}
	if err := eng.Apply(muxEntry(921, "udp", in, exitPort, tgt, "s")); err != nil {
		t.Fatal(err)
	}

	c, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", in))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	for i := 0; i < 3; i++ {
		msg := fmt.Sprintf("udp-over-mux-%d", i)
		if _, err := c.Write([]byte(msg)); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 64)
		n, err := c.Read(buf)
		if err != nil || string(buf[:n]) != msg {
			t.Fatalf("udp echo %d: got %q err=%v", i, buf[:n], err)
		}
	}
}

func TestMuxProbeAndWrongSecret(t *testing.T) {
	tgt, stop := startTCPEchoServer(t)
	defer stop()

	eng := NewUserspaceEngine()
	defer eng.Close()
	exitPort := reserveFreeUDPPort(t)
	in := reserveFreeTCPPort(t)
	if err := eng.Apply(muxExit(-930, exitPort, "right")); err != nil {
		t.Fatal(err)
	}
	if err := eng.Apply(muxEntry(931, "tcp", in, exitPort, tgt, "right")); err != nil {
		t.Fatal(err)
	}
	// Probe needs an established session: make one by sending a connection first.
	echoOnce(t, fmt.Sprintf("127.0.0.1:%d", in), "warm")
	ms, err := eng.ProbeTunnel(931, 3*time.Second)
	if err != nil || ms < 0 || ms > 2000 { // Windows clock granularity can read a sub-ms loopback RTT as 0
		t.Fatalf("probe: ms=%v err=%v", ms, err)
	}

	// An entry holding the wrong secret must fail fast, not hang.
	in2 := reserveFreeTCPPort(t)
	if err := eng.Apply(muxEntry(932, "tcp", in2, exitPort, tgt, "WRONG")); err != nil {
		t.Fatal(err)
	}
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", in2), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(8 * time.Second))
	start := time.Now()
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("expected the connection to be closed")
	}
	if d := time.Since(start); d > 7*time.Second {
		t.Fatalf("wrong-secret entry took %v to fail", d)
	}
}

// A re-sync with an identical rule (panel restart) must not drop live connections.
func TestReapplyIdenticalRuleKeepsLiveConnections(t *testing.T) {
	tgt, stop := startTCPEchoServer(t)
	defer stop()

	eng := NewUserspaceEngine()
	defer eng.Close()
	port := reserveFreeTCPPort(t)
	rule := protocol.ForwardRule{
		ID: 940, Name: "same", Engine: protocol.EngineUserspace, Protocol: "tcp",
		TunnelType: protocol.TunnelTypePortForward, Role: protocol.RoleDirect,
		ListenAddr: "127.0.0.1", InPort: port, TargetAddr: tgt,
	}
	if err := eng.Apply(rule); err != nil {
		t.Fatal(err)
	}
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = c.Write([]byte("before"))
	buf := make([]byte, 6)
	if _, err := io.ReadFull(c, buf); err != nil {
		t.Fatal(err)
	}

	if err := eng.Apply(rule); err != nil { // identical re-apply
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("after!")); err != nil {
		t.Fatalf("live connection was dropped by an identical re-apply: %v", err)
	}
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "after!" {
		t.Fatalf("live connection broken after re-apply: %q %v", buf, err)
	}
}

// If the exit goes away the entry detects it through smux keepalive and recovers on the next
// connection once the exit is back (no manual intervention).
func TestMuxRecoversAfterExitRestart(t *testing.T) {
	oe, ot := muxKeepAliveEvery, muxKeepAliveTimeout
	muxKeepAliveEvery, muxKeepAliveTimeout = 200*time.Millisecond, 800*time.Millisecond
	defer func() { muxKeepAliveEvery, muxKeepAliveTimeout = oe, ot }()

	tgt, stop := startTCPEchoServer(t)
	defer stop()
	eng := NewUserspaceEngine()
	defer eng.Close()
	exitPort := reserveFreeUDPPort(t)
	in := reserveFreeTCPPort(t)
	if err := eng.Apply(muxExit(-950, exitPort, "s")); err != nil {
		t.Fatal(err)
	}
	if err := eng.Apply(muxEntry(951, "tcp", in, exitPort, tgt, "s")); err != nil {
		t.Fatal(err)
	}
	addr := fmt.Sprintf("127.0.0.1:%d", in)
	echoOnce(t, addr, "first")

	_ = eng.Delete(-950) // exit disappears
	time.Sleep(2 * time.Second)
	if err := eng.Apply(muxExit(-950, exitPort, "s")); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		c, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err == nil {
			_ = c.SetDeadline(time.Now().Add(3 * time.Second))
			_, _ = c.Write([]byte("again"))
			buf := make([]byte, 5)
			if _, err := io.ReadFull(c, buf); err == nil && string(buf) == "again" {
				c.Close()
				return
			}
			c.Close()
		}
		if time.Now().After(deadline) {
			t.Fatal("entry did not recover after the exit came back")
		}
		time.Sleep(300 * time.Millisecond)
	}
}
