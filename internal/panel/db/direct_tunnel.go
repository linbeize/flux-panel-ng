package db

import "gorm.io/gorm"

// TunnelTypeDirect is the Tunnel.Type value for a plain port-forward ("direct") tunnel.
const TunnelTypeDirect = 1

// EnsureDirectTunnel makes sure node has a direct (type 1) tunnel entering through it,
// creating one named after the node when missing. Returns true if one was created.
func EnsureDirectTunnel(gdb *gorm.DB, node Node) (bool, error) {
	var count int64
	if err := gdb.Model(&Tunnel{}).
		Where("type = ? AND in_node_id = ?", TunnelTypeDirect, node.ID).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}
	t := Tunnel{
		Name:         node.Name,
		Engine:       "auto",
		Type:         TunnelTypeDirect,
		Protocol:     "both",
		FlowMode:     FlowModeDouble,
		TrafficRatio: 1.0,
		InNodeID:     node.ID,
		ListenAddr:   "0.0.0.0",
		Status:       StatusActive,
	}
	if err := gdb.Create(&t).Error; err != nil {
		return false, err
	}
	return true, nil
}

// EnsureAllDirectTunnels backfills a direct tunnel for every existing node.
func EnsureAllDirectTunnels(gdb *gorm.DB) error {
	var nodes []Node
	if err := gdb.Find(&nodes).Error; err != nil {
		return err
	}
	for _, n := range nodes {
		if _, err := EnsureDirectTunnel(gdb, n); err != nil {
			return err
		}
	}
	return nil
}
