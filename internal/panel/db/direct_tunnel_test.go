package db

import "testing"

func TestEnsureDirectTunnelIdempotentAndBackfill(t *testing.T) {
	gdb, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	n := Node{Name: "hk", Secret: "s1", ServerIP: "1.1.1.1", PortStart: 10000, PortEnd: 20000, EnginesJSON: "[]"}
	if err := gdb.Create(&n).Error; err != nil {
		t.Fatal(err)
	}
	if err := EnsureAllDirectTunnels(gdb); err != nil {
		t.Fatal(err)
	}
	created, err := EnsureDirectTunnel(gdb, n)
	if err != nil || created {
		t.Fatalf("second call must be a no-op, created=%v err=%v", created, err)
	}
	var tuns []Tunnel
	gdb.Where("in_node_id = ?", n.ID).Find(&tuns)
	if len(tuns) != 1 || tuns[0].Type != TunnelTypeDirect || tuns[0].Name != "hk" {
		t.Fatalf("unexpected tunnels: %+v", tuns)
	}
}
