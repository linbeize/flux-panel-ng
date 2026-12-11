package service

import (
	"strings"
	"testing"

	"flux-panel-ng/internal/panel/db"
	"flux-panel-ng/internal/panel/hub"
	"flux-panel-ng/internal/protocol"
)

func TestVersionAtLeast(t *testing.T) {
	cases := []struct {
		v, min string
		want   bool
	}{
		{"1.1.0", "1.1.0", true},
		{"1.1.1", "1.1.0", true},
		{"1.10.0", "1.2.0", true},
		{"2.0.0", "1.9.9", true},
		{"v1.1.0", "1.1.0", true},
		{"1.1.0+abc", "1.1.0", true},
		{"1.0.15", "1.1.0", false},
		{"1.0.5+f4725c7", "1.1.0", false},
		{"dev", "1.1.0", false},
		{"", "1.1.0", false},
	}
	for _, c := range cases {
		if got := VersionAtLeast(c.v, c.min); got != c.want {
			t.Errorf("VersionAtLeast(%q,%q)=%v want %v", c.v, c.min, got, c.want)
		}
	}
}

func newMuxFixture(t *testing.T, inVer, outVer string) (*ForwardService, db.Node, db.Node) {
	t.Helper()
	gdb, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	in := db.Node{Name: "in", Secret: "s-in", ServerIP: "10.1.1.1", PortStart: 20000, PortEnd: 20100, Version: inVer, EnginesJSON: "[]"}
	out := db.Node{Name: "out", Secret: "s-out", ServerIP: "10.2.2.2, 2001:db8::2", PortStart: 30000, PortEnd: 30100, Version: outVer, EnginesJSON: "[]"}
	if err := gdb.Create(&in).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&out).Error; err != nil {
		t.Fatal(err)
	}
	return NewForwardService(gdb, hub.NewHub(gdb)), in, out
}

func TestPrepareMuxTunnelGatesOnAgentVersionAndPicksPort(t *testing.T) {
	s, in, out := newMuxFixture(t, "1.1.0", "1.0.15")
	tun := db.Tunnel{Name: "t", Type: protocol.TunnelTypeTLSTunnel, FECEnabled: true, Mux: true, InNodeID: in.ID, OutNodeID: out.ID}
	err := s.PrepareMuxTunnel(&tun, 0, 0)
	if err == nil || !strings.Contains(err.Error(), "out") {
		t.Fatalf("old exit agent must be rejected, got %v", err)
	}

	s, in, out = newMuxFixture(t, "1.1.0", "1.1.0")
	tun = db.Tunnel{Name: "t", Type: protocol.TunnelTypeTLSTunnel, FECEnabled: true, Mux: true, InNodeID: in.ID, OutNodeID: out.ID}
	if err := s.PrepareMuxTunnel(&tun, 0, 0); err != nil {
		t.Fatal(err)
	}
	if tun.OutPort < out.PortStart || tun.OutPort > out.PortEnd {
		t.Fatalf("picked port %d outside range", tun.OutPort)
	}

	// mux without FEC is refused
	bad := db.Tunnel{Name: "x", Type: protocol.TunnelTypeTLSTunnel, FECEnabled: false, Mux: true, InNodeID: in.ID, OutNodeID: out.ID}
	if err := s.PrepareMuxTunnel(&bad, 0, 0); err == nil {
		t.Fatal("mux without FEC must be rejected")
	}
	// non-mux zeroes any port
	plain := db.Tunnel{OutPort: 1234}
	if err := s.PrepareMuxTunnel(&plain, 0, 0); err != nil || plain.OutPort != 0 {
		t.Fatalf("non-mux should clear out_port, got %d err=%v", plain.OutPort, err)
	}
}

func TestMuxExitPortConflictsAreDetected(t *testing.T) {
	s, in, out := newMuxFixture(t, "1.1.0", "1.1.0")
	first := db.Tunnel{Name: "a", Type: protocol.TunnelTypeTLSTunnel, Protocol: "both", FlowMode: 2, TrafficRatio: 1, Engine: "userspace",
		ListenAddr: "0.0.0.0", FECEnabled: true, Mux: true, InNodeID: in.ID, OutNodeID: out.ID, Status: db.StatusActive}
	if err := s.PrepareMuxTunnel(&first, 30050, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.gdb.Create(&first).Error; err != nil {
		t.Fatal(err)
	}

	second := db.Tunnel{Name: "b", Type: protocol.TunnelTypeTLSTunnel, FECEnabled: true, Mux: true, InNodeID: in.ID, OutNodeID: out.ID}
	if err := s.PrepareMuxTunnel(&second, 30050, 0); err == nil {
		t.Fatal("two tunnels must not share an exit port on the same node")
	}
	// the tunnel itself may keep its port when edited
	again := first
	if err := s.PrepareMuxTunnel(&again, 30050, first.ID); err != nil {
		t.Fatalf("a tunnel must be able to keep its own port: %v", err)
	}
	// forwards must also avoid the tunnel's exit port on that node
	if err := s.checkPortFree(out.ID, 30050, 0); err == nil {
		t.Fatal("a forward port must not collide with a mux exit port")
	}
}

func TestBuildRulesForNodeMuxEmitsOneExitRulePerTunnel(t *testing.T) {
	s, in, out := newMuxFixture(t, "1.1.0", "1.1.0")
	tun := db.Tunnel{Name: "fec", Type: protocol.TunnelTypeTLSTunnel, Protocol: "both", FlowMode: 2, TrafficRatio: 1, Engine: "userspace",
		ListenAddr: "0.0.0.0", FECEnabled: true, FECDataShards: 10, FECParityShards: 3, Mux: true,
		InNodeID: in.ID, OutNodeID: out.ID, OutPort: 30050, Status: db.StatusActive}
	if err := s.gdb.Create(&tun).Error; err != nil {
		t.Fatal(err)
	}
	for i, tgt := range []string{"1.1.1.1:25565", "8.8.8.8:443"} {
		f := db.Forward{UserID: 1, Name: "f", TunnelID: tun.ID, InPort: 20001 + i, RemoteAddr: tgt, Status: db.StatusActive}
		if err := s.gdb.Create(&f).Error; err != nil {
			t.Fatal(err)
		}
	}

	entry, err := s.BuildRulesForNode(in.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entry) != 2 {
		t.Fatalf("entry node should get 2 entry rules, got %d", len(entry))
	}
	for _, r := range entry {
		if !r.Mux || r.Role != protocol.RoleEntry || r.MuxTarget == "" || r.TargetAddr != "10.2.2.2:30050" {
			t.Fatalf("bad mux entry rule: %+v", r)
		}
	}

	exit, err := s.BuildRulesForNode(out.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(exit) != 1 {
		t.Fatalf("exit node must get exactly ONE shared exit rule for 2 forwards, got %d", len(exit))
	}
	x := exit[0]
	if !x.Mux || x.Role != protocol.RoleExit || x.InPort != 30050 || x.TargetAddr != "" || x.ID != muxExitRuleID(tun.ID) {
		t.Fatalf("bad mux exit rule: %+v", x)
	}
	if entry[0].TLSSecret != x.TLSSecret {
		t.Fatal("entry and exit must derive the same tunnel secret")
	}
}
