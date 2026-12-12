package service

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"flux-panel-ng/internal/panel/db"
	"flux-panel-ng/internal/protocol"
)

// MinMuxAgentVersion is the first agent release that speaks the multiplexed FEC tunnel.
const MinMuxAgentVersion = "1.1.0"

// muxExitIDBase keeps the per-tunnel exit rule IDs clear of forward IDs (which are positive;
// legacy exit rules use -forwardID, which is far smaller in magnitude).
const muxExitIDBase = 1_000_000_000

func muxExitRuleID(tunnelID int64) int64 { return -(muxExitIDBase + tunnelID) }

// VersionAtLeast compares dotted numeric versions ("1.0.15", "v1.1.0", "1.1.0+abc").
// Anything unparsable (e.g. "dev" or empty) is treated as too old.
func VersionAtLeast(v, min string) bool {
	parse := func(s string) ([]int, bool) {
		s = strings.TrimPrefix(strings.TrimSpace(s), "v")
		if i := strings.IndexAny(s, "+-"); i >= 0 {
			s = s[:i]
		}
		if s == "" {
			return nil, false
		}
		var out []int
		for _, p := range strings.Split(s, ".") {
			n, err := strconv.Atoi(p)
			if err != nil {
				return nil, false
			}
			out = append(out, n)
		}
		return out, true
	}
	a, ok1 := parse(v)
	b, ok2 := parse(min)
	if !ok1 || !ok2 {
		return false
	}
	for i := 0; i < len(a) || i < len(b); i++ {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return true
}

// PrepareMuxTunnel validates a multiplexed FEC tunnel and fixes its shared exit port.
// requestedPort > 0 asks for a specific port; otherwise an existing tun.OutPort is kept, or a
// free one is picked from the exit node's range. excludeTunnelID is the tunnel being edited.
func (s *ForwardService) PrepareMuxTunnel(tun *db.Tunnel, requestedPort int, excludeTunnelID int64) error {
	if !tun.Mux {
		tun.OutPort = 0
		return nil
	}
	if tun.Type != protocol.TunnelTypeTLSTunnel || !tun.FECEnabled {
		return errors.New("mux (shared exit port) is only available for FEC tunnels")
	}
	var inNode, outNode db.Node
	if err := s.gdb.First(&inNode, tun.InNodeID).Error; err != nil {
		return errors.New("entry node not found")
	}
	if err := s.gdb.First(&outNode, tun.OutNodeID).Error; err != nil {
		return errors.New("exit node not found")
	}
	for _, n := range []db.Node{inNode, outNode} {
		if !VersionAtLeast(n.Version, MinMuxAgentVersion) {
			v := n.Version
			if v == "" {
				v = "unknown (node never connected)"
			}
			return fmt.Errorf("node %q runs agent %s; the shared-port FEC tunnel needs agent >= %s — reinstall the agent on that node first", n.Name, v, MinMuxAgentVersion)
		}
	}

	port := requestedPort
	if port <= 0 {
		port = tun.OutPort
	}
	if port > 0 {
		if port < outNode.PortStart || port > outNode.PortEnd {
			return fmt.Errorf("out_port %d outside exit node range [%d, %d]", port, outNode.PortStart, outNode.PortEnd)
		}
		if err := s.checkPortFreeExcludingTunnel(outNode.ID, port, excludeTunnelID); err != nil {
			return err
		}
	} else {
		picked, err := s.pickRandomFreePort(outNode)
		if err != nil {
			return err
		}
		port = picked
	}
	tun.OutPort = port
	return nil
}

// muxExitRule is the single exit-side rule of a multiplexed tunnel: it has no fixed target.
func muxExitRule(tun db.Tunnel, outNode db.Node) protocol.ForwardRule {
	return protocol.ForwardRule{
		ID:              muxExitRuleID(tun.ID),
		Name:            tun.Name + " (mux exit)",
		Engine:          protocol.EngineUserspace,
		Protocol:        tun.Protocol,
		TunnelType:      protocol.TunnelTypeTLSTunnel,
		Role:            protocol.RoleExit,
		ListenAddr:      tun.ListenAddr,
		InPort:          tun.OutPort,
		OutInterface:    tun.InterfaceName,
		TLSSecret:       tlsTunnelSecret(outNode.Secret, tun.ID),
		FECEnabled:      tun.FECEnabled,
		FECDataShards:   tun.FECDataShards,
		FECParityShards: tun.FECParityShards,
		FECEncrypt:      tun.FECEncrypt,
		Mux:             true,
	}
}

// muxEntryRule is a forward's entry-side rule on a multiplexed tunnel.
func muxEntryRule(fwd db.Forward, tun db.Tunnel, outNode db.Node, mbps int) protocol.ForwardRule {
	return protocol.ForwardRule{
		ID:              fwd.ID,
		Name:            fwd.Name,
		Engine:          protocol.EngineUserspace,
		Protocol:        tun.Protocol,
		TunnelType:      protocol.TunnelTypeTLSTunnel,
		Role:            protocol.RoleEntry,
		ListenAddr:      tun.ListenAddr,
		InPort:          fwd.InPort,
		TargetAddr:      hostPort(FirstHost(outNode.ServerIP), tun.OutPort),
		OutInterface:    tun.InterfaceName,
		SpeedLimitMbps:  mbps,
		TLSServerName:   FirstHost(outNode.ServerIP),
		TLSSecret:       tlsTunnelSecret(outNode.Secret, tun.ID),
		FECEnabled:      tun.FECEnabled,
		FECDataShards:   tun.FECDataShards,
		FECParityShards: tun.FECParityShards,
		FECEncrypt:      tun.FECEncrypt,
		Mux:             true,
		MuxTarget:       fwd.RemoteAddr,
	}
}

func (s *ForwardService) otherActiveForwards(tunnelID, excludeFwdID int64) int64 {
	var n int64
	s.gdb.Model(&db.Forward{}).
		Where("tunnel_id = ? AND status = ? AND id <> ?", tunnelID, db.StatusActive, excludeFwdID).
		Count(&n)
	return n
}

// pushMuxForward applies the shared exit rule (idempotent on the agent) and the forward's
// entry rule.
func (s *ForwardService) pushMuxForward(fwd db.Forward, tun db.Tunnel, outNode db.Node, mbps int) error {
	if tun.OutPort <= 0 {
		return errors.New("mux tunnel has no exit port")
	}
	if !s.hub.IsOnline(tun.InNodeID) || !s.hub.IsOnline(tun.OutNodeID) {
		return errors.New("both entry and exit nodes must be online for the FEC tunnel")
	}
	if _, err := s.hub.SendRPC(tun.OutNodeID, protocol.TypeApplyRule, muxExitRule(tun, outNode), 10*time.Second); err != nil {
		return fmt.Errorf("exit node apply failed: %w", err)
	}
	if _, err := s.hub.SendRPC(tun.InNodeID, protocol.TypeApplyRule, muxEntryRule(fwd, tun, outNode, mbps), 10*time.Second); err != nil {
		if s.otherActiveForwards(tun.ID, fwd.ID) == 0 {
			_, _ = s.hub.SendRPC(tun.OutNodeID, protocol.TypeDeleteRule, protocol.DeleteRulePayload{RuleID: muxExitRuleID(tun.ID)}, 5*time.Second)
		}
		return fmt.Errorf("entry node apply failed: %w", err)
	}
	return nil
}

// ReleaseForwardOutPorts clears the per-forward exit ports of a tunnel that has just been
// switched to the shared-port (mux) mode.
func (s *ForwardService) ReleaseForwardOutPorts(tunnelID int64) error {
	return s.gdb.Model(&db.Forward{}).Where("tunnel_id = ?", tunnelID).Update("out_port", 0).Error
}
