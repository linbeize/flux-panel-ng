package api

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"flux-panel-ng/internal/panel/auth"
	"flux-panel-ng/internal/panel/db"
	"flux-panel-ng/internal/protocol"
)

func randomSecret(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// --- Nodes ---

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	var nodes []db.Node
	if err := s.gdb.Order("id ASC").Find(&nodes).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Hide node secrets from non-admin users
	if claims.Role != db.RoleAdmin {
		for i := range nodes {
			nodes[i].Secret = ""
		}
	}
	writeJSON(w, http.StatusOK, nodes)
}

func (s *Server) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string `json:"name"`
		ServerIP  string `json:"server_ip"`
		PortStart int    `json:"port_start"`
		PortEnd   int    `json:"port_end"`
		Secret    string `json:"secret"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.ServerIP = strings.TrimSpace(req.ServerIP)
	if req.Name == "" || req.ServerIP == "" {
		writeErr(w, http.StatusBadRequest, "name and server_ip are required")
		return
	}
	if req.PortStart <= 0 {
		req.PortStart = 10000
	}
	if req.PortEnd <= 0 {
		req.PortEnd = 65000
	}
	if req.PortStart > req.PortEnd || req.PortEnd > 65535 {
		writeErr(w, http.StatusBadRequest, "invalid port range")
		return
	}
	if strings.TrimSpace(req.Secret) == "" {
		req.Secret = randomSecret(16)
	}

	node := db.Node{
		Name:        req.Name,
		Secret:      req.Secret,
		ServerIP:    req.ServerIP,
		PortStart:   req.PortStart,
		PortEnd:     req.PortEnd,
		Status:      db.StatusDisabled,
		EnginesJSON: "[]",
	}
	if err := s.gdb.Create(&node).Error; err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := db.EnsureDirectTunnel(s.gdb, node); err != nil {
		writeErr(w, http.StatusInternalServerError, "node created but direct tunnel failed: "+err.Error())
		return
	}
	if claims := auth.ClaimsFromContext(r.Context()); claims != nil {
		s.recordAudit(r, claims.UserID, claims.Username, "audit", "node.create", node.Name, node.ServerIP)
	}
	writeJSON(w, http.StatusCreated, node)
}

func (s *Server) handleUpdateNode(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid node id")
		return
	}
	var node db.Node
	if err := s.gdb.First(&node, id).Error; err != nil {
		writeErr(w, http.StatusNotFound, "node not found")
		return
	}
	var req struct {
		Name      string `json:"name"`
		ServerIP  string `json:"server_ip"`
		PortStart int    `json:"port_start"`
		PortEnd   int    `json:"port_end"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	oldName := node.Name
	if strings.TrimSpace(req.Name) != "" {
		node.Name = strings.TrimSpace(req.Name)
	}
	if strings.TrimSpace(req.ServerIP) != "" {
		node.ServerIP = strings.TrimSpace(req.ServerIP)
	}
	if req.PortStart > 0 {
		node.PortStart = req.PortStart
	}
	if req.PortEnd > 0 {
		node.PortEnd = req.PortEnd
	}
	if node.PortStart > node.PortEnd || node.PortEnd > 65535 {
		writeErr(w, http.StatusBadRequest, "invalid port range")
		return
	}
	if err := s.gdb.Save(&node).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if node.Name != oldName {
		// keep the auto-created direct tunnel's name in sync with its node
		s.gdb.Model(&db.Tunnel{}).
			Where("type = ? AND in_node_id = ? AND name = ?", db.TunnelTypeDirect, node.ID, oldName).
			Update("name", node.Name)
	}
	if claims := auth.ClaimsFromContext(r.Context()); claims != nil {
		s.recordAudit(r, claims.UserID, claims.Username, "audit", "node.update", node.Name, node.ServerIP)
	}
	writeJSON(w, http.StatusOK, node)
}

func (s *Server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid node id")
		return
	}
	// Custom (TLS) tunnels referencing the node block deletion; its auto-created
	// direct tunnel is removed together with the node unless rules still use it.
	var tunCount int64
	s.gdb.Model(&db.Tunnel{}).
		Where("(in_node_id = ? OR out_node_id = ?) AND type <> ?", id, id, db.TunnelTypeDirect).
		Count(&tunCount)
	if tunCount > 0 {
		writeErr(w, http.StatusBadRequest, "cannot delete node still referenced by tunnels")
		return
	}
	var directIDs []int64
	s.gdb.Model(&db.Tunnel{}).Where("in_node_id = ? AND type = ?", id, db.TunnelTypeDirect).Pluck("id", &directIDs)
	if len(directIDs) > 0 {
		var fwdCount int64
		s.gdb.Model(&db.Forward{}).Where("tunnel_id IN ?", directIDs).Count(&fwdCount)
		if fwdCount > 0 {
			writeErr(w, http.StatusBadRequest, "cannot delete node that still has forwarding rules; delete the rules first")
			return
		}
		s.gdb.Where("id IN ?", directIDs).Delete(&db.Tunnel{})
	}
	s.gdb.Where("node_id = ?", id).Delete(&db.UserNode{})
	if err := s.gdb.Delete(&db.Node{}, id).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if claims := auth.ClaimsFromContext(r.Context()); claims != nil {
		s.recordAudit(r, claims.UserID, claims.Username, "audit", "node.delete", strconv.FormatInt(id, 10), "")
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleNodeInstall(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid node id")
		return
	}
	var node db.Node
	if err := s.gdb.First(&node, id).Error; err != nil {
		writeErr(w, http.StatusNotFound, "node not found")
		return
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	panelURL := fmt.Sprintf("%s://%s", scheme, r.Host)
	cmd := fmt.Sprintf("flux-agent -panel %s -secret %s", panelURL, node.Secret)
	systemd := fmt.Sprintf(`[Unit]
Description=Flux Agent (%s)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/local/bin/flux-agent -panel %s -secret %s
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target`, node.Name, panelURL, node.Secret)

	oneClick := fmt.Sprintf("curl -fsSL %s/install-agent.sh | sudo bash -s -- -p %s -s %s", panelURL, panelURL, node.Secret)
	uninstall := fmt.Sprintf("curl -fsSL %s/install-agent.sh | sudo bash -s -- --uninstall", panelURL)

	writeJSON(w, http.StatusOK, map[string]string{
		"panel_url": panelURL,
		"secret":    node.Secret,
		"one_click": oneClick,
		"uninstall": uninstall,
		"command":   cmd,
		"systemd":   systemd,
	})
}

// --- Tunnels ---

func (s *Server) handleListTunnels(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	var tunnels []db.Tunnel
	if claims.Role == db.RoleAdmin {
		if err := s.gdb.Order("id ASC").Find(&tunnels).Error; err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		// A user may use a direct tunnel when granted its node, and a TLS tunnel
		// when granted both its entry and exit nodes.
		var grants []db.UserNode
		s.gdb.Where("user_id = ? AND status = ?", claims.UserID, db.StatusActive).Find(&grants)
		if len(grants) > 0 {
			nowMs := time.Now().UnixMilli()
			allowed := make(map[int64]bool, len(grants))
			for _, g := range grants {
				if g.ExpTime == 0 || g.ExpTime > nowMs {
					allowed[g.NodeID] = true
				}
			}
			var all []db.Tunnel
			s.gdb.Where("status = ?", db.StatusActive).Order("id ASC").Find(&all)
			for _, t := range all {
				if !allowed[t.InNodeID] {
					continue
				}
				if t.Type != db.TunnelTypeDirect && !allowed[t.OutNodeID] {
					continue
				}
				tunnels = append(tunnels, t)
			}
		}
	}
	writeJSON(w, http.StatusOK, tunnels)
}

func (s *Server) handleCreateTunnel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name          string  `json:"name"`
		Engine        string  `json:"engine"`
		Type          int     `json:"type"`
		Protocol      string  `json:"protocol"`
		FlowMode      int     `json:"flow_mode"`
		TrafficRatio  float64 `json:"traffic_ratio"`
		InNodeID      int64   `json:"in_node_id"`
		OutNodeID     int64   `json:"out_node_id"`
		ListenAddr      string  `json:"listen_addr"`
		InterfaceName   string  `json:"interface_name"`
		FECEnabled      bool    `json:"fec_enabled"`
		FECDataShards   int     `json:"fec_data_shards"`
		FECParityShards int     `json:"fec_parity_shards"`
		FECEncrypt      bool    `json:"fec_encrypt"`
		Mux             bool    `json:"mux"`
		OutPort         int     `json:"out_port"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || req.InNodeID <= 0 {
		writeErr(w, http.StatusBadRequest, "name and in_node_id are required")
		return
	}
	if req.Type == 0 {
		req.Type = protocol.TunnelTypePortForward
	}
	if req.Type == protocol.TunnelTypeTLSTunnel && req.OutNodeID <= 0 {
		writeErr(w, http.StatusBadRequest, "out_node_id is required for TLS tunnel")
		return
	}
	if req.Type == protocol.TunnelTypeTLSTunnel {
		if req.InNodeID == req.OutNodeID {
			writeErr(w, http.StatusBadRequest, "entry and exit nodes must be different")
			return
		}
		var nodeCount int64
		s.gdb.Model(&db.Node{}).Where("id IN ?", []int64{req.InNodeID, req.OutNodeID}).Count(&nodeCount)
		if nodeCount != 2 {
			writeErr(w, http.StatusBadRequest, "entry or exit node does not exist")
			return
		}
	}
	if req.Engine == "" {
		req.Engine = protocol.EngineAuto
	}
	if req.Protocol == "" {
		req.Protocol = "both"
	}
	if req.FlowMode == 0 {
		req.FlowMode = db.FlowModeDouble
	}
	if req.TrafficRatio <= 0 {
		req.TrafficRatio = 1.0
	}
	if strings.TrimSpace(req.ListenAddr) == "" {
		req.ListenAddr = "0.0.0.0"
	}

	if req.FECDataShards <= 0 {
		req.FECDataShards = 10
	}
	if req.FECParityShards <= 0 {
		req.FECParityShards = 3
	}
	if req.FECEnabled && (req.FECDataShards > 128 || req.FECParityShards > 128) {
		writeErr(w, http.StatusBadRequest, "fec shards must be between 1 and 128")
		return
	}

	tun := db.Tunnel{
		Name:            req.Name,
		Engine:          req.Engine,
		Type:            req.Type,
		Protocol:        req.Protocol,
		FlowMode:        req.FlowMode,
		TrafficRatio:    req.TrafficRatio,
		InNodeID:        req.InNodeID,
		OutNodeID:       req.OutNodeID,
		ListenAddr:      req.ListenAddr,
		InterfaceName:   strings.TrimSpace(req.InterfaceName),
		FECEnabled:      req.FECEnabled && req.Type == protocol.TunnelTypeTLSTunnel,
		FECDataShards:   req.FECDataShards,
		FECParityShards: req.FECParityShards,
		FECEncrypt:      req.FECEncrypt && req.FECEnabled && req.Type == protocol.TunnelTypeTLSTunnel,
		Mux:             req.Mux,
		Status:          db.StatusActive,
	}
	if err := s.svc.PrepareMuxTunnel(&tun, req.OutPort, 0); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.gdb.Create(&tun).Error; err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if claims := auth.ClaimsFromContext(r.Context()); claims != nil {
		s.recordAudit(r, claims.UserID, claims.Username, "audit", "tunnel.create", tun.Name, tun.Engine)
	}
	writeJSON(w, http.StatusCreated, tun)
}

func (s *Server) handleUpdateTunnel(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid tunnel id")
		return
	}
	var tun db.Tunnel
	if err := s.gdb.First(&tun, id).Error; err != nil {
		writeErr(w, http.StatusNotFound, "tunnel not found")
		return
	}
	prev := tun
	migrateToMux := false
	var req struct {
		Name          string  `json:"name"`
		Engine        string  `json:"engine"`
		Type          int     `json:"type"`
		Protocol      string  `json:"protocol"`
		FlowMode      int     `json:"flow_mode"`
		TrafficRatio  float64 `json:"traffic_ratio"`
		InNodeID      int64   `json:"in_node_id"`
		OutNodeID     int64   `json:"out_node_id"`
		ListenAddr      string  `json:"listen_addr"`
		InterfaceName   string  `json:"interface_name"`
		FECEnabled      *bool   `json:"fec_enabled"`
		FECDataShards   *int    `json:"fec_data_shards"`
		FECParityShards *int    `json:"fec_parity_shards"`
		FECEncrypt      *bool   `json:"fec_encrypt"`
		Mux             *bool   `json:"mux"`
		OutPort         *int    `json:"out_port"`
		Status          *int    `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		tun.Name = strings.TrimSpace(req.Name)
	}
	if req.Engine != "" {
		tun.Engine = req.Engine
	}
	if req.Type > 0 {
		tun.Type = req.Type
	}
	if req.Protocol != "" {
		tun.Protocol = req.Protocol
	}
	if req.FlowMode > 0 {
		tun.FlowMode = req.FlowMode
	}
	if req.TrafficRatio > 0 {
		tun.TrafficRatio = req.TrafficRatio
	}
	if req.InNodeID > 0 {
		tun.InNodeID = req.InNodeID
	}
	tun.OutNodeID = req.OutNodeID
	if strings.TrimSpace(req.ListenAddr) != "" {
		tun.ListenAddr = strings.TrimSpace(req.ListenAddr)
	}
	tun.InterfaceName = strings.TrimSpace(req.InterfaceName)
	if req.FECEnabled != nil {
		tun.FECEnabled = *req.FECEnabled && tun.Type == protocol.TunnelTypeTLSTunnel
	}
	if req.FECDataShards != nil && *req.FECDataShards >= 1 && *req.FECDataShards <= 128 {
		tun.FECDataShards = *req.FECDataShards
	}
	if req.FECParityShards != nil && *req.FECParityShards >= 1 && *req.FECParityShards <= 128 {
		tun.FECParityShards = *req.FECParityShards
	}
	if req.FECEncrypt != nil {
		tun.FECEncrypt = *req.FECEncrypt
	}
	if !tun.FECEnabled || tun.Type != protocol.TunnelTypeTLSTunnel {
		tun.FECEncrypt = false
	}
	if req.Status != nil {
		tun.Status = *req.Status
	}
	if req.Mux != nil {
		tun.Mux = *req.Mux
	}
	reqPort := 0
	if req.OutPort != nil {
		reqPort = *req.OutPort
	}
	if tun.Mux || prev.Mux {
		var fwdCount int64
		s.gdb.Model(&db.Forward{}).Where("tunnel_id = ?", tun.ID).Count(&fwdCount)
		// Switching a legacy FEC tunnel to mux in place is allowed (its rules are migrated);
		// every other structural change needs the rules removed first.
		upgradingToMux := tun.Mux && !prev.Mux && prev.FECEnabled && tun.FECEnabled &&
			tun.InNodeID == prev.InNodeID && tun.OutNodeID == prev.OutNodeID
		if fwdCount > 0 && !upgradingToMux && (tun.Mux != prev.Mux || tun.InNodeID != prev.InNodeID || tun.OutNodeID != prev.OutNodeID ||
			(reqPort > 0 && reqPort != prev.OutPort) || tun.FECEnabled != prev.FECEnabled) {
			writeErr(w, http.StatusBadRequest, "this tunnel has forwarding rules: delete them before changing mux (back to separate ports), entry/exit nodes, FEC or the exit port")
			return
		}
		migrateToMux = upgradingToMux && fwdCount > 0
	}
	if err := s.svc.PrepareMuxTunnel(&tun, reqPort, tun.ID); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := s.gdb.Save(&tun).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if migrateToMux {
		// the forwards no longer own exit ports; the resync below swaps their per-rule exit
		// listeners for the single shared one
		if err := s.svc.ReleaseForwardOutPorts(tun.ID); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	s.svc.ResyncNode(tun.InNodeID)
	if tun.OutNodeID > 0 {
		s.svc.ResyncNode(tun.OutNodeID)
	}
	if claims := auth.ClaimsFromContext(r.Context()); claims != nil {
		s.recordAudit(r, claims.UserID, claims.Username, "audit", "tunnel.update", tun.Name, tun.Engine)
	}
	writeJSON(w, http.StatusOK, tun)
}

func (s *Server) handleDeleteTunnel(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid tunnel id")
		return
	}
	var fwdCount int64
	s.gdb.Model(&db.Forward{}).Where("tunnel_id = ?", id).Count(&fwdCount)
	if fwdCount > 0 {
		writeErr(w, http.StatusBadRequest, "cannot delete tunnel with existing forwards")
		return
	}
	if err := s.gdb.Delete(&db.Tunnel{}, id).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if claims := auth.ClaimsFromContext(r.Context()); claims != nil {
		s.recordAudit(r, claims.UserID, claims.Username, "audit", "tunnel.delete", strconv.FormatInt(id, 10), "")
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- Users ---

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	var users []db.User
	if err := s.gdb.Order("id ASC").Find(&users).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username       string `json:"username"`
		Password       string `json:"password"`
		Role           int    `json:"role"`
		ExpTime        int64  `json:"exp_time"`
		FlowLimitBytes int64  `json:"flow_limit_bytes"`
		FlowResetDay   int    `json:"flow_reset_day"`
		MaxForwards    int    `json:"max_forwards"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || len(req.Password) < 6 {
		writeErr(w, http.StatusBadRequest, "username and password (min 6 chars) are required")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "hash password failed")
		return
	}
	if req.MaxForwards <= 0 {
		req.MaxForwards = 20
	}
	if req.FlowResetDay < 0 || req.FlowResetDay > 28 {
		req.FlowResetDay = 1
	}

	usr := db.User{
		Username:       req.Username,
		PasswordHash:   hash,
		Role:           req.Role,
		ExpTime:        req.ExpTime,
		FlowLimitBytes: req.FlowLimitBytes,
		FlowResetDay:   req.FlowResetDay,
		MaxForwards:    req.MaxForwards,
		Status:         db.StatusActive,
	}
	if err := s.gdb.Create(&usr).Error; err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if claims := auth.ClaimsFromContext(r.Context()); claims != nil {
		s.recordAudit(r, claims.UserID, claims.Username, "audit", "user.create", usr.Username, "")
	}
	writeJSON(w, http.StatusCreated, usr)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var usr db.User
	if err := s.gdb.First(&usr, id).Error; err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	var req struct {
		Password       string `json:"password"`
		ExpTime        *int64 `json:"exp_time"`
		FlowLimitBytes *int64 `json:"flow_limit_bytes"`
		FlowResetDay   *int   `json:"flow_reset_day"`
		MaxForwards    *int   `json:"max_forwards"`
		Status         *int   `json:"status"`
		ResetFlow      bool   `json:"reset_flow"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Password != "" {
		if len(req.Password) < 6 {
			writeErr(w, http.StatusBadRequest, "password must be at least 6 chars")
			return
		}
		hash, err := auth.HashPassword(req.Password)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		usr.PasswordHash = hash
	}
	if req.ExpTime != nil {
		usr.ExpTime = *req.ExpTime
	}
	if req.FlowLimitBytes != nil {
		usr.FlowLimitBytes = *req.FlowLimitBytes
	}
	if req.FlowResetDay != nil {
		usr.FlowResetDay = *req.FlowResetDay
	}
	if req.MaxForwards != nil {
		usr.MaxForwards = *req.MaxForwards
	}
	if req.Status != nil {
		usr.Status = *req.Status
		if usr.Status == db.StatusDisabled {
			s.svc.PauseUserForwards(usr.ID)
		}
	}
	if req.ResetFlow {
		usr.InFlow = 0
		usr.OutFlow = 0
	}
	if err := s.gdb.Save(&usr).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if claims := auth.ClaimsFromContext(r.Context()); claims != nil {
		s.recordAudit(r, claims.UserID, claims.Username, "audit", "user.update", usr.Username, "")
	}
	writeJSON(w, http.StatusOK, usr)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid user id")
		return
	}
	claims := auth.ClaimsFromContext(r.Context())
	if claims.UserID == id {
		writeErr(w, http.StatusBadRequest, "cannot delete your own account")
		return
	}
	s.svc.PauseUserForwards(id)
	s.gdb.Where("user_id = ?", id).Delete(&db.Forward{})
	s.gdb.Where("user_id = ?", id).Delete(&db.UserTunnel{})
	s.gdb.Where("user_id = ?", id).Delete(&db.UserNode{})
	if err := s.gdb.Delete(&db.User{}, id).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, claims.UserID, claims.Username, "audit", "user.delete", strconv.FormatInt(id, 10), "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- UserNodes (per-node permissions + quota) ---

func (s *Server) handleListUserNodes(w http.ResponseWriter, r *http.Request) {
	var items []db.UserNode
	q := s.gdb.Order("id ASC")
	if uid := r.URL.Query().Get("user_id"); uid != "" {
		q = q.Where("user_id = ?", uid)
	}
	if err := q.Find(&items).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateUserNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID         int64 `json:"user_id"`
		NodeID         int64 `json:"node_id"`
		SpeedLimitID   int64 `json:"speed_limit_id"`
		MaxForwards    int   `json:"max_forwards"`
		FlowLimitBytes int64 `json:"flow_limit_bytes"`
		FlowResetDay   int   `json:"flow_reset_day"`
		ExpTime        int64 `json:"exp_time"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.UserID <= 0 || req.NodeID <= 0 {
		writeErr(w, http.StatusBadRequest, "user_id and node_id are required")
		return
	}
	var n int64
	s.gdb.Model(&db.Node{}).Where("id = ?", req.NodeID).Count(&n)
	if n == 0 {
		writeErr(w, http.StatusBadRequest, "node not found")
		return
	}
	s.gdb.Model(&db.UserNode{}).Where("user_id = ? AND node_id = ?", req.UserID, req.NodeID).Count(&n)
	if n > 0 {
		writeErr(w, http.StatusBadRequest, "user already has permission for this node")
		return
	}
	if req.MaxForwards <= 0 {
		req.MaxForwards = 10
	}
	if req.FlowResetDay <= 0 {
		req.FlowResetDay = 1
	}
	un := db.UserNode{
		UserID:         req.UserID,
		NodeID:         req.NodeID,
		SpeedLimitID:   req.SpeedLimitID,
		MaxForwards:    req.MaxForwards,
		FlowLimitBytes: req.FlowLimitBytes,
		FlowResetDay:   req.FlowResetDay,
		ExpTime:        req.ExpTime,
		Status:         db.StatusActive,
	}
	if err := s.gdb.Create(&un).Error; err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, un)
}

func (s *Server) handleUpdateUserNode(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	var un db.UserNode
	if err := s.gdb.First(&un, id).Error; err != nil {
		writeErr(w, http.StatusNotFound, "user_node not found")
		return
	}
	var req struct {
		SpeedLimitID   *int64 `json:"speed_limit_id"`
		MaxForwards    *int   `json:"max_forwards"`
		FlowLimitBytes *int64 `json:"flow_limit_bytes"`
		FlowResetDay   *int   `json:"flow_reset_day"`
		ExpTime        *int64 `json:"exp_time"`
		Status         *int   `json:"status"`
		ResetFlow      bool   `json:"reset_flow"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.SpeedLimitID != nil {
		un.SpeedLimitID = *req.SpeedLimitID
	}
	if req.MaxForwards != nil {
		un.MaxForwards = *req.MaxForwards
	}
	if req.FlowLimitBytes != nil {
		un.FlowLimitBytes = *req.FlowLimitBytes
	}
	if req.FlowResetDay != nil {
		un.FlowResetDay = *req.FlowResetDay
	}
	if req.ExpTime != nil {
		un.ExpTime = *req.ExpTime
	}
	if req.Status != nil {
		un.Status = *req.Status
		if un.Status == db.StatusDisabled {
			s.svc.PauseUserNodeForwards(un.UserID, un.NodeID, false)
		}
	}
	if req.ResetFlow {
		un.InFlow = 0
		un.OutFlow = 0
	}
	if err := s.gdb.Save(&un).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.svc.ResyncNode(un.NodeID)
	writeJSON(w, http.StatusOK, un)
}

func (s *Server) handleDeleteUserNode(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	var un db.UserNode
	if err := s.gdb.First(&un, id).Error; err == nil {
		s.svc.PauseUserNodeForwards(un.UserID, un.NodeID, false)
	}
	if err := s.gdb.Delete(&db.UserNode{}, id).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- SpeedLimits ---

func (s *Server) handleListSpeedLimits(w http.ResponseWriter, r *http.Request) {
	var limits []db.SpeedLimit
	if err := s.gdb.Order("id ASC").Find(&limits).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, limits)
}

func (s *Server) handleCreateSpeedLimit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string `json:"name"`
		SpeedMbps int    `json:"speed_mbps"`
		TunnelID  int64  `json:"tunnel_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || req.SpeedMbps <= 0 {
		writeErr(w, http.StatusBadRequest, "name and positive speed_mbps are required")
		return
	}
	sl := db.SpeedLimit{
		Name:      req.Name,
		SpeedMbps: req.SpeedMbps,
		TunnelID:  req.TunnelID,
		Status:    db.StatusActive,
	}
	if err := s.gdb.Create(&sl).Error; err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, sl)
}

func (s *Server) handleUpdateSpeedLimit(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	var sl db.SpeedLimit
	if err := s.gdb.First(&sl, id).Error; err != nil {
		writeErr(w, http.StatusNotFound, "speed limit not found")
		return
	}
	var req struct {
		Name      string `json:"name"`
		SpeedMbps int    `json:"speed_mbps"`
		TunnelID  *int64 `json:"tunnel_id"`
		Status    *int   `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		sl.Name = strings.TrimSpace(req.Name)
	}
	if req.SpeedMbps > 0 {
		sl.SpeedMbps = req.SpeedMbps
	}
	if req.TunnelID != nil {
		sl.TunnelID = *req.TunnelID
	}
	if req.Status != nil {
		sl.Status = *req.Status
	}
	if err := s.gdb.Save(&sl).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sl)
}

func (s *Server) handleDeleteSpeedLimit(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := s.gdb.Delete(&db.SpeedLimit{}, id).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
