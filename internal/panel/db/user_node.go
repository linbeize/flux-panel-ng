package db

import "gorm.io/gorm"

// UserNode grants a non-admin user access to a node together with that grant's quota.
// Direct forwards need a grant on the entry node; tunnel forwards need grants on both
// the entry and the exit node. Quotas (speed/flow/expiry/max rules) are taken from the
// entry node's grant.
type UserNode struct {
	ID             int64  `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID         int64  `gorm:"not null;uniqueIndex:idx_user_node" json:"user_id"`
	NodeID         int64  `gorm:"not null;uniqueIndex:idx_user_node" json:"node_id"`
	SpeedLimitID   int64  `gorm:"not null;default:0" json:"speed_limit_id"`
	MaxForwards    int    `gorm:"not null;default:10" json:"max_forwards"`
	FlowLimitBytes int64  `gorm:"not null;default:0" json:"flow_limit_bytes"`
	InFlow         int64  `gorm:"not null;default:0" json:"in_flow"`
	OutFlow        int64  `gorm:"not null;default:0" json:"out_flow"`
	FlowResetDay   int    `gorm:"not null;default:1" json:"flow_reset_day"`
	LastResetMonth string `gorm:"size:16;not null;default:''" json:"last_reset_month"`
	ExpTime        int64  `gorm:"not null;default:0" json:"exp_time"`
	Status         int    `gorm:"not null;default:1" json:"status"`
}

// MigrateUserTunnelsToNodes converts legacy per-tunnel grants into per-node grants.
// It runs only while user_nodes is empty, so it is safe to call on every startup.
// A tunnel grant becomes a grant on the tunnel's entry node (carrying the quota) and,
// for TLS tunnels, on its exit node (access only). Existing (user,node) pairs are kept.
func MigrateUserTunnelsToNodes(gdb *gorm.DB) error {
	var existing int64
	if err := gdb.Model(&UserNode{}).Count(&existing).Error; err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}
	var uts []UserTunnel
	if err := gdb.Order("id ASC").Find(&uts).Error; err != nil {
		return err
	}
	for _, ut := range uts {
		var tun Tunnel
		if err := gdb.First(&tun, ut.TunnelID).Error; err != nil {
			continue
		}
		nodeIDs := []int64{tun.InNodeID}
		if tun.Type != TunnelTypeDirect && tun.OutNodeID > 0 {
			nodeIDs = append(nodeIDs, tun.OutNodeID)
		}
		for i, nid := range nodeIDs {
			var n int64
			gdb.Model(&UserNode{}).Where("user_id = ? AND node_id = ?", ut.UserID, nid).Count(&n)
			if n > 0 {
				continue
			}
			un := UserNode{
				UserID:         ut.UserID,
				NodeID:         nid,
				MaxForwards:    ut.MaxForwards,
				FlowResetDay:   ut.FlowResetDay,
				LastResetMonth: ut.LastResetMonth,
				ExpTime:        ut.ExpTime,
				Status:         ut.Status,
			}
			if i == 0 { // entry node carries the quota and usage
				un.SpeedLimitID = ut.SpeedLimitID
				un.FlowLimitBytes = ut.FlowLimitBytes
				un.InFlow = ut.InFlow
				un.OutFlow = ut.OutFlow
			}
			if err := gdb.Create(&un).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
