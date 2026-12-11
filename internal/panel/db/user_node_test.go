package db

import "testing"

func TestMigrateUserTunnelsToNodes(t *testing.T) {
	gdb, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	a := Node{Name: "a", Secret: "sa", ServerIP: "1.1.1.1", PortStart: 1000, PortEnd: 2000, EnginesJSON: "[]"}
	b := Node{Name: "b", Secret: "sb", ServerIP: "2.2.2.2", PortStart: 1000, PortEnd: 2000, EnginesJSON: "[]"}
	gdb.Create(&a)
	gdb.Create(&b)
	tls := Tunnel{Name: "a-b", Type: 2, Engine: "userspace", Protocol: "both", FlowMode: 2, TrafficRatio: 1, InNodeID: a.ID, OutNodeID: b.ID, ListenAddr: "0.0.0.0", Status: StatusActive}
	gdb.Create(&tls)
	gdb.Create(&UserTunnel{UserID: 7, TunnelID: tls.ID, SpeedLimitID: 3, MaxForwards: 5, FlowLimitBytes: 100, InFlow: 10, Status: StatusActive})

	if err := MigrateUserTunnelsToNodes(gdb); err != nil {
		t.Fatal(err)
	}
	var got []UserNode
	gdb.Order("node_id ASC").Find(&got)
	if len(got) != 2 {
		t.Fatalf("want 2 grants (entry+exit), got %d", len(got))
	}
	entry, exit := got[0], got[1]
	if entry.NodeID != a.ID || entry.SpeedLimitID != 3 || entry.FlowLimitBytes != 100 || entry.InFlow != 10 {
		t.Fatalf("entry grant should carry quota: %+v", entry)
	}
	if exit.NodeID != b.ID || exit.FlowLimitBytes != 0 || exit.SpeedLimitID != 0 {
		t.Fatalf("exit grant should be access-only: %+v", exit)
	}
	// idempotent
	if err := MigrateUserTunnelsToNodes(gdb); err != nil {
		t.Fatal(err)
	}
	var n int64
	gdb.Model(&UserNode{}).Count(&n)
	if n != 2 {
		t.Fatalf("migration must be idempotent, got %d rows", n)
	}
}
