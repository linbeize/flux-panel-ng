package service

import (
	"fmt"
	"time"

	"flux-panel-ng/internal/panel/db"
	"flux-panel-ng/internal/protocol"
)

// tunnelNodeIDs lists the node IDs a user must hold grants on to use tun
// (entry node first; exit node too for TLS tunnels).
func tunnelNodeIDs(tun db.Tunnel) []int64 {
	ids := []int64{tun.InNodeID}
	if tun.Type == protocol.TunnelTypeTLSTunnel && tun.OutNodeID > 0 {
		ids = append(ids, tun.OutNodeID)
	}
	return ids
}

// checkNodeAccess verifies that a non-admin user holds active, unexpired grants on every
// node of tun, and returns the entry-node grant (which carries the quota).
func (s *ForwardService) checkNodeAccess(userID int64, tun db.Tunnel) (db.UserNode, error) {
	var entry db.UserNode
	now := time.Now().UnixMilli()
	for i, nid := range tunnelNodeIDs(tun) {
		var g db.UserNode
		if err := s.gdb.Where("user_id = ? AND node_id = ?", userID, nid).First(&g).Error; err != nil {
			return entry, fmt.Errorf("no permission for node #%d", nid)
		}
		if g.Status != db.StatusActive {
			return entry, fmt.Errorf("permission for node #%d is disabled", nid)
		}
		if g.ExpTime > 0 && now > g.ExpTime {
			return entry, fmt.Errorf("permission for node #%d has expired", nid)
		}
		if i == 0 {
			entry = g
		}
	}
	return entry, nil
}

// entryGrant returns the quota-holding grant for userID on tun's entry node, if any.
func (s *ForwardService) entryGrant(userID int64, tun db.Tunnel) (db.UserNode, error) {
	var g db.UserNode
	err := s.gdb.Where("user_id = ? AND node_id = ?", userID, tun.InNodeID).First(&g).Error
	return g, err
}

// PauseUserNodeForwards pauses the user's active forwards on tunnels that enter through
// nodeID, and (unless entryOnly) tunnels that exit through it.
func (s *ForwardService) PauseUserNodeForwards(userID, nodeID int64, entryOnly bool) {
	q := s.gdb.Model(&db.Tunnel{})
	if entryOnly {
		q = q.Where("in_node_id = ?", nodeID)
	} else {
		q = q.Where("in_node_id = ? OR out_node_id = ?", nodeID, nodeID)
	}
	var ids []int64
	if err := q.Pluck("id", &ids).Error; err != nil {
		return
	}
	for _, id := range ids {
		s.PauseUserTunnelForwards(userID, id)
	}
}

