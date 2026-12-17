package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"flux-panel-ng/internal/protocol"
)

func reserveFreeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func reserveFreeUDPPort(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	port := pc.LocalAddr().(*net.UDPAddr).Port
	_ = pc.Close()
	return port
}

func startTCPEchoServer(t *testing.T) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("start tcp echo: %v", err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func startUDPEchoServer(t *testing.T) (string, func()) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("start udp echo: %v", err)
	}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = pc.WriteTo(buf[:n], addr)
		}
	}()
	return pc.LocalAddr().String(), func() { _ = pc.Close() }
}

func TestUserspaceTCPAndUDPForwardingAndStats(t *testing.T) {
	tcpTarget, stopTCP := startTCPEchoServer(t)
	defer stopTCP()
	udpTarget, stopUDP := startUDPEchoServer(t)
	defer stopUDP()

	eng := NewUserspaceEngine()
	defer eng.Close()

	tcpPort := reserveFreeTCPPort(t)
	if err := eng.Apply(protocol.ForwardRule{
		ID:         101,
		Name:       "tcp-test",
		Engine:     protocol.EngineUserspace,
		Protocol:   "tcp",
		TunnelType: protocol.TunnelTypePortForward,
		Role:       protocol.RoleDirect,
		ListenAddr: "127.0.0.1",
		InPort:     tcpPort,
		TargetAddr: tcpTarget,
	}); err != nil {
		t.Fatalf("Apply TCP rule: %v", err)
	}

	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", tcpPort), 2*time.Second)
	if err != nil {
		t.Fatalf("dial forwarded tcp: %v", err)
	}
	payload := []byte("hello-flux-tcp-payload")
	if _, err := conn.Write(payload); err != nil {
		t.Fatalf("write tcp: %v", err)
	}
	reply := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, reply); err != nil {
		t.Fatalf("read tcp: %v", err)
	}
	_ = conn.Close()
	if !bytes.Equal(reply, payload) {
		t.Fatalf("tcp mismatch: got %q want %q", reply, payload)
	}

	udpPort := reserveFreeUDPPort(t)
	if err := eng.Apply(protocol.ForwardRule{
		ID:         102,
		Name:       "udp-test",
		Engine:     protocol.EngineUserspace,
		Protocol:   "udp",
		TunnelType: protocol.TunnelTypePortForward,
		Role:       protocol.RoleDirect,
		ListenAddr: "127.0.0.1",
		InPort:     udpPort,
		TargetAddr: udpTarget,
	}); err != nil {
		t.Fatalf("Apply UDP rule: %v", err)
	}

	uConn, err := net.DialTimeout("udp", fmt.Sprintf("127.0.0.1:%d", udpPort), 2*time.Second)
	if err != nil {
		t.Fatalf("dial forwarded udp: %v", err)
	}
	udpMsg := []byte("hello-flux-udp")
	if _, err := uConn.Write(udpMsg); err != nil {
		t.Fatalf("write udp: %v", err)
	}
	_ = uConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	uReply := make([]byte, len(udpMsg))
	n, err := uConn.Read(uReply)
	_ = uConn.Close()
	if err != nil || !bytes.Equal(uReply[:n], udpMsg) {
		t.Fatalf("udp mismatch: err=%v got=%q", err, uReply[:n])
	}

	// Give counters a brief moment to flush
	time.Sleep(30 * time.Millisecond)
	stats, err := eng.CollectStats()
	if err != nil {
		t.Fatalf("CollectStats: %v", err)
	}
	if stats[101].InBytes < uint64(len(payload)) || stats[101].OutBytes < uint64(len(payload)) {
		t.Fatalf("unexpected tcp stats: %+v", stats[101])
	}
	if stats[102].InBytes < uint64(len(udpMsg)) || stats[102].OutBytes < uint64(len(udpMsg)) {
		t.Fatalf("unexpected udp stats: %+v", stats[102])
	}
}

func TestUserspaceTLSTunnelEntryToExit(t *testing.T) {
	tcpTarget, stopTCP := startTCPEchoServer(t)
	defer stopTCP()

	eng := NewUserspaceEngine()
	defer eng.Close()

	exitPort := reserveFreeTCPPort(t)
	entryPort := reserveFreeTCPPort(t)
	secret := "shared-tunnel-secret"

	if err := eng.Apply(protocol.ForwardRule{
		ID:         -201,
		Name:       "tls-exit",
		Engine:     protocol.EngineUserspace,
		Protocol:   "tcp",
		TunnelType: protocol.TunnelTypeTLSTunnel,
		Role:       protocol.RoleExit,
		ListenAddr: "127.0.0.1",
		InPort:     exitPort,
		TargetAddr: tcpTarget,
		TLSSecret:  secret,
	}); err != nil {
		t.Fatalf("Apply TLS exit: %v", err)
	}

	if err := eng.Apply(protocol.ForwardRule{
		ID:            201,
		Name:          "tls-entry",
		Engine:        protocol.EngineUserspace,
		Protocol:      "tcp",
		TunnelType:    protocol.TunnelTypeTLSTunnel,
		Role:          protocol.RoleEntry,
		ListenAddr:    "127.0.0.1",
		InPort:        entryPort,
		TargetAddr:    fmt.Sprintf("127.0.0.1:%d", exitPort),
		TLSServerName: "127.0.0.1",
		TLSSecret:     secret,
	}); err != nil {
		t.Fatalf("Apply TLS entry: %v", err)
	}

	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", entryPort), 2*time.Second)
	if err != nil {
		t.Fatalf("dial TLS entry: %v", err)
	}
	defer conn.Close()
	msg := []byte("encrypted-tunnel-data-12345")
	if _, err := conn.Write(msg); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, len(msg))
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(buf, msg) {
		t.Fatalf("tls tunnel echo mismatch: got %q", buf)
	}
}

func TestManagerAutoDispatchAndEBPFStub(t *testing.T) {
	tc := NewTCShaper()
	mgr := NewManager(NewNftablesEngine(tc), NewUserspaceEngine(), NewEBPFEngine(), tc)
	defer mgr.Close()

	// TLS tunnel always resolves to userspace even when Engine="auto"
	resolved, err := mgr.ResolveEngine(protocol.ForwardRule{
		ID:         1,
		Engine:     protocol.EngineAuto,
		TunnelType: protocol.TunnelTypeTLSTunnel,
	})
	if err != nil || resolved != protocol.EngineUserspace {
		t.Fatalf("expected userspace for TLS auto, got %q err=%v", resolved, err)
	}

	// eBPF stub explicitly returns reserved error
	if _, err := mgr.ResolveEngine(protocol.ForwardRule{
		ID:     2,
		Engine: protocol.EngineEBPF,
	}); err == nil {
		t.Fatal("expected error resolving reserved ebpf engine")
	}
}

func TestUserspaceFECTunnelEntryToExit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		encrypt bool
	}{
		{name: "plain", encrypt: false},
		{name: "aes256", encrypt: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tcpTarget, stopTCP := startTCPEchoServer(t)
			defer stopTCP()

			eng := NewUserspaceEngine()
			defer eng.Close()

			exitPort := reserveFreeUDPPort(t)
			entryPort := reserveFreeTCPPort(t)
			secret := "shared-fec-secret"

			if err := eng.Apply(protocol.ForwardRule{
				ID:              -301,
				Name:            "fec-exit",
				Engine:          protocol.EngineUserspace,
				Protocol:        "tcp",
				TunnelType:      protocol.TunnelTypeTLSTunnel,
				Role:            protocol.RoleExit,
				ListenAddr:      "127.0.0.1",
				InPort:          exitPort,
				TargetAddr:      tcpTarget,
				TLSSecret:       secret,
				FECEnabled:      true,
				FECDataShards:   10,
				FECParityShards: 3,
				FECEncrypt:      tc.encrypt,
			}); err != nil {
				t.Fatalf("Apply FEC exit: %v", err)
			}

			if err := eng.Apply(protocol.ForwardRule{
				ID:              301,
				Name:            "fec-entry",
				Engine:          protocol.EngineUserspace,
				Protocol:        "tcp",
				TunnelType:      protocol.TunnelTypeTLSTunnel,
				Role:            protocol.RoleEntry,
				ListenAddr:      "127.0.0.1",
				InPort:          entryPort,
				TargetAddr:      fmt.Sprintf("127.0.0.1:%d", exitPort),
				TLSSecret:       secret,
				FECEnabled:      true,
				FECDataShards:   10,
				FECParityShards: 3,
				FECEncrypt:      tc.encrypt,
			}); err != nil {
				t.Fatalf("Apply FEC entry: %v", err)
			}

			conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", entryPort), 2*time.Second)
			if err != nil {
				t.Fatalf("dial FEC entry: %v", err)
			}
			defer conn.Close()
			msg := []byte("kcp-reed-solomon-fec-tunnel-ok")
			if _, err := conn.Write(msg); err != nil {
				t.Fatalf("write: %v", err)
			}
			buf := make([]byte, len(msg))
			if _, err := io.ReadFull(conn, buf); err != nil {
				t.Fatalf("read: %v", err)
			}
			if !bytes.Equal(buf, msg) {
				t.Fatalf("fec tunnel echo mismatch: got %q", buf)
			}
		})
	}
}

func TestUserspaceFECTunnelProbe(t *testing.T) {
	tcpTarget, stopTCP := startTCPEchoServer(t)
	defer stopTCP()

	eng := NewUserspaceEngine()
	defer eng.Close()

	exitPort := reserveFreeUDPPort(t)
	entryPort := reserveFreeTCPPort(t)
	secret := "probe-secret"
	mk := func(id int64, role string, in int, target string) protocol.ForwardRule {
		return protocol.ForwardRule{
			ID: id, Name: "probe", Engine: protocol.EngineUserspace, Protocol: "tcp",
			TunnelType: protocol.TunnelTypeTLSTunnel, Role: role, ListenAddr: "127.0.0.1",
			InPort: in, TargetAddr: target, TLSSecret: secret,
			FECEnabled: true, FECDataShards: 10, FECParityShards: 3,
		}
	}
	if err := eng.Apply(mk(-401, protocol.RoleExit, exitPort, tcpTarget)); err != nil {
		t.Fatal(err)
	}
	if err := eng.Apply(mk(401, protocol.RoleEntry, entryPort, fmt.Sprintf("127.0.0.1:%d", exitPort))); err != nil {
		t.Fatal(err)
	}

	ms, err := eng.ProbeTunnel(401, 3*time.Second)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if ms < 0 || ms > 2000 { // Windows clock granularity can read a sub-ms loopback RTT as 0
		t.Fatalf("implausible RTT %.3f ms", ms)
	}
	if _, err := eng.ProbeTunnel(9999, time.Second); err == nil {
		t.Fatal("expected error for unknown rule")
	}
	if _, err := eng.ProbeTunnel(-401, time.Second); err == nil {
		t.Fatal("exit rule must not be probe-able")
	}
}

func TestRelayIdleTimeoutClosesSilentConnections(t *testing.T) {
	a1, a2 := net.Pipe() // "client" side: a1 is the relay's end, a2 stays silent
	b1, b2 := net.Pipe() // "upstream" side
	defer a2.Close()
	defer b2.Close()

	var in, out atomic.Uint64
	finished := make(chan struct{})
	start := time.Now()
	go func() {
		relayBidirectionalIdle(context.Background(), a1, b1, &in, &out, nil, 300*time.Millisecond)
		close(finished)
	}()

	select {
	case <-finished:
		if d := time.Since(start); d < 250*time.Millisecond {
			t.Fatalf("closed too early: %v", d)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("silent relay was not closed by the idle timeout")
	}
}

func TestRelayIdleTimeoutKeepsActiveConnections(t *testing.T) {
	a1, a2 := net.Pipe()
	b1, b2 := net.Pipe()
	defer a2.Close()
	defer b2.Close()

	var in, out atomic.Uint64
	finished := make(chan struct{})
	go func() {
		relayBidirectionalIdle(context.Background(), a1, b1, &in, &out, nil, 300*time.Millisecond)
		close(finished)
	}()
	go io.Copy(io.Discard, b2)

	// Send a byte every 100ms for ~900ms: well past the idle window, but never silent.
	for i := 0; i < 9; i++ {
		if _, err := a2.Write([]byte{1}); err != nil {
			t.Fatalf("active relay was closed early: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	select {
	case <-finished:
		t.Fatal("active relay should still be open")
	default:
	}
}

// Regression: when the player (client) side of a FEC tunnel disconnects, KCP never tells the
// exit node, so the exit used to hold its TCP connection to the real target forever.
func TestFECTunnelExitReleasesTargetConnectionAfterEntryGoesAway(t *testing.T) {
	old := kcpIdleTimeout
	kcpIdleTimeout = 600 * time.Millisecond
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
		_, _ = io.Copy(io.Discard, c) // returns when the exit node closes its end
		closed <- struct{}{}
	}()

	eng := NewUserspaceEngine()
	defer eng.Close()
	exitPort := reserveFreeUDPPort(t)
	entryPort := reserveFreeTCPPort(t)
	mk := func(id int64, role string, in int, target string) protocol.ForwardRule {
		return protocol.ForwardRule{
			ID: id, Name: "leak", Engine: protocol.EngineUserspace, Protocol: "tcp",
			TunnelType: protocol.TunnelTypeTLSTunnel, Role: role, ListenAddr: "127.0.0.1",
			InPort: in, TargetAddr: target, TLSSecret: "leak-secret",
			FECEnabled: true, FECDataShards: 10, FECParityShards: 3,
		}
	}
	if err := eng.Apply(mk(-501, protocol.RoleExit, exitPort, ln.Addr().String())); err != nil {
		t.Fatal(err)
	}
	if err := eng.Apply(mk(501, protocol.RoleEntry, entryPort, fmt.Sprintf("127.0.0.1:%d", exitPort))); err != nil {
		t.Fatal(err)
	}

	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", entryPort), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	_ = c.Close() // player leaves; the entry drops its KCP session without notifying the exit

	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("exit node never released its TCP connection to the target (leak)")
	}
}

type stubReadyEngine struct{ name string }

func (s *stubReadyEngine) Name() string                                   { return s.name }
func (s *stubReadyEngine) Available() (bool, string)                      { return true, "ok" }
func (s *stubReadyEngine) Apply(protocol.ForwardRule) error               { return nil }
func (s *stubReadyEngine) Delete(int64) error                             { return nil }
func (s *stubReadyEngine) Sync([]protocol.ForwardRule) error              { return nil }
func (s *stubReadyEngine) CollectStats() (map[int64]TrafficDelta, error)  { return nil, nil }
func (s *stubReadyEngine) Close() error                                   { return nil }

func TestManagerAutoDispatchesIPv6TargetToUserspace(t *testing.T) {
	tc := NewTCShaper()
	mgr := NewManager(&stubReadyEngine{name: protocol.EngineNftables}, NewUserspaceEngine(), NewEBPFEngine(), tc)
	defer mgr.Close()

	// IPv4 target with engine=auto prefers nftables when ready.
	v4Eng, err := mgr.ResolveEngine(protocol.ForwardRule{
		ID:         1,
		Engine:     protocol.EngineAuto,
		TargetAddr: "1.1.1.1:80",
	})
	if err != nil || v4Eng != protocol.EngineNftables {
		t.Fatalf("expected nftables for IPv4 auto, got %q err=%v", v4Eng, err)
	}

	// Literal IPv6 target with engine=auto routes to dual-stack userspace.
	v6Eng, err := mgr.ResolveEngine(protocol.ForwardRule{
		ID:         2,
		Engine:     protocol.EngineAuto,
		TargetAddr: "[2605:6f06:2000:80::11]:22",
	})
	if err != nil || v6Eng != protocol.EngineUserspace {
		t.Fatalf("expected userspace for IPv6 auto, got %q err=%v", v6Eng, err)
	}
}

func TestUserspaceDualStackIPv4AndIPv6ToIPv6Target(t *testing.T) {
	ln, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()

	eng := NewUserspaceEngine()
	defer eng.Close()

	inPort := reserveFreeTCPPort(t)
	if err := eng.Apply(protocol.ForwardRule{
		ID:         601,
		Name:       "dualstack-to-v6",
		Engine:     protocol.EngineUserspace,
		Protocol:   "tcp",
		TunnelType: protocol.TunnelTypePortForward,
		Role:       protocol.RoleDirect,
		ListenAddr: "0.0.0.0",
		InPort:     inPort,
		TargetAddr: ln.Addr().String(),
	}); err != nil {
		t.Fatalf("Apply dual-stack forward: %v", err)
	}

	for _, clientAddr := range []string{
		fmt.Sprintf("127.0.0.1:%d", inPort),
		fmt.Sprintf("[::1]:%d", inPort),
	} {
		conn, err := net.DialTimeout("tcp", clientAddr, 2*time.Second)
		if err != nil {
			t.Fatalf("dial %s: %v", clientAddr, err)
		}
		msg := []byte("dualstack-to-ipv6-" + clientAddr)
		if _, err := conn.Write(msg); err != nil {
			_ = conn.Close()
			t.Fatalf("write %s: %v", clientAddr, err)
		}
		buf := make([]byte, len(msg))
		if _, err := io.ReadFull(conn, buf); err != nil {
			_ = conn.Close()
			t.Fatalf("read %s: %v", clientAddr, err)
		}
		_ = conn.Close()
		if !bytes.Equal(buf, msg) {
			t.Fatalf("mismatch on %s: got %q", clientAddr, buf)
		}
	}
}
