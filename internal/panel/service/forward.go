package service

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"flux-panel-ng/internal/panel/db"
	"flux-panel-ng/internal/panel/hub"
	"flux-panel-ng/internal/protocol"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ForwardService manages forward lifecycle, rule synchronization, and traffic billing.
type ForwardService struct {
	gdb    *gorm.DB
	hub    *hub.Hub
	flowMu sync.Mutex
}

// NewForwardService constructs a ForwardService and attaches it as the hub's AgentHandler.
func NewForwardService(gdb *gorm.DB, h *hub.Hub) *ForwardService {
	svc := &ForwardService{gdb: gdb, hub: h}
	h.SetHandler(svc)
	return svc
}

// CreateForwardReq defines inputs to create a forwarding rule.
type CreateForwardReq struct {
	Name       string `json:"name"`
	TunnelID   int64  `json:"tunnel_id"`
	InPort     int    `json:"in_port"`
	OutPort    int    `json:"out_port"`
	RemoteAddr string `json:"remote_addr"`
	Engine     string `json:"engine"` // optional per-rule override; empty = follow tunnel
}

// UpdateForwardReq defines inputs to edit an existing forwarding rule.
type UpdateForwardReq struct {
	Name       string `json:"name"`
	TunnelID   int64  `json:"tunnel_id"`
	InPort     int    `json:"in_port"`
	OutPort    int    `json:"out_port"`
	RemoteAddr string `json:"remote_addr"`
	Engine     string `json:"engine"` // optional per-rule override; empty = follow tunnel
}

// OnAgentAuthenticated builds all active rules owned by nodeID for initial sync.
func (s *ForwardService) OnAgentAuthenticated(nodeID int64) ([]protocol.ForwardRule, error) {
	return s.BuildRulesForNode(nodeID)
}

// BuildRulesForNode collects all active ForwardRules that execute on nodeID.
func (s *ForwardService) BuildRulesForNode(nodeID int64) ([]protocol.ForwardRule, error) {
	var tunnels []db.Tunnel
	if err := s.gdb.Where("in_node_id = ? OR out_node_id = ?", nodeID, nodeID).Find(&tunnels).Error; err != nil {
		return nil, err
	}
	if len(tunnels) == 0 {
		return nil, nil
	}

	tunnelMap := make(map[int64]db.Tunnel, len(tunnels))
	tunnelIDs := make([]int64, 0, len(tunnels))
	for _, t := range tunnels {
		tunnelMap[t.ID] = t
		tunnelIDs = append(tunnelIDs, t.ID)
	}

	var forwards []db.Forward
	if err := s.gdb.Where("tunnel_id IN ? AND status = ?", tunnelIDs, db.StatusActive).Find(&forwards).Error; err != nil {
		return nil, err
	}

	// Preload nodes and speed limits
	nodeMap := make(map[int64]db.Node)
	var nodes []db.Node
	if err := s.gdb.Find(&nodes).Error; err == nil {
		for _, n := range nodes {
			nodeMap[n.ID] = n
		}
	}

	speedMap := make(map[int64]int)
	var limits []db.SpeedLimit
	if err := s.gdb.Where("status = ?", db.StatusActive).Find(&limits).Error; err == nil {
		for _, l := range limits {
			speedMap[l.ID] = l.SpeedMbps
		}
	}

	var uts []db.UserNode
	_ = s.gdb.Find(&uts).Error
	utSpeed := make(map[string]int)
	for _, ut := range uts {
		if ut.SpeedLimitID > 0 {
			key := fmt.Sprintf("%d:%d", ut.UserID, ut.NodeID)
			utSpeed[key] = speedMap[ut.SpeedLimitID]
		}
	}

	var rules []protocol.ForwardRule
	muxExitDone := make(map[int64]bool)
	for _, f := range forwards {
		t, ok := tunnelMap[f.TunnelID]
		if !ok || t.Status != db.StatusActive {
			continue
		}
		mbps := utSpeed[fmt.Sprintf("%d:%d", f.UserID, t.InNodeID)]

		if t.Mux && t.Type == protocol.TunnelTypeTLSTunnel {
			outNode, ok := nodeMap[t.OutNodeID]
			if !ok || t.OutPort <= 0 {
				continue
			}
			if t.InNodeID == nodeID {
				rules = append(rules, muxEntryRule(f, t, outNode, mbps))
			}
			if t.OutNodeID == nodeID && !muxExitDone[t.ID] {
				muxExitDone[t.ID] = true
				rules = append(rules, muxExitRule(t, outNode))
			}
			continue
		}

		if t.InNodeID == nodeID {
			if t.Type == protocol.TunnelTypeTLSTunnel {
				outNode, ok := nodeMap[t.OutNodeID]
				if !ok {
					continue
				}
				rules = append(rules, protocol.ForwardRule{
					ID:              f.ID,
					Name:            f.Name,
					Engine:          protocol.EngineUserspace,
					Protocol:        t.Protocol,
					TunnelType:      protocol.TunnelTypeTLSTunnel,
					Role:            protocol.RoleEntry,
					ListenAddr:      t.ListenAddr,
					InPort:          f.InPort,
					TargetAddr:      net.JoinHostPort(FirstHost(outNode.ServerIP), strconv.Itoa(f.OutPort)),
					OutInterface:    t.InterfaceName,
					SpeedLimitMbps:  mbps,
					TLSServerName:   FirstHost(outNode.ServerIP),
					TLSSecret:       tlsTunnelSecret(outNode.Secret, t.ID),
					FECEnabled:      t.FECEnabled,
					FECDataShards:   t.FECDataShards,
					FECParityShards: t.FECParityShards,
					FECEncrypt:      t.FECEncrypt,
				})
			} else {
				rules = append(rules, protocol.ForwardRule{
					ID:             f.ID,
					Name:           f.Name,
					Engine:         effectiveEngine(f, t),
					Protocol:       t.Protocol,
					TunnelType:     protocol.TunnelTypePortForward,
					Role:           protocol.RoleDirect,
					ListenAddr:     t.ListenAddr,
					InPort:         f.InPort,
					TargetAddr:     f.RemoteAddr,
					OutInterface:   t.InterfaceName,
					SpeedLimitMbps: mbps,
				})
			}
		}

		if t.Type == protocol.TunnelTypeTLSTunnel && t.OutNodeID == nodeID {
			outNode := nodeMap[t.OutNodeID]
			rules = append(rules, protocol.ForwardRule{
				ID:              -f.ID, // Negative ID avoids collision and prevents double billing
				Name:            f.Name + " (exit)",
				Engine:          protocol.EngineUserspace,
				Protocol:        t.Protocol,
				TunnelType:      protocol.TunnelTypeTLSTunnel,
				Role:            protocol.RoleExit,
				ListenAddr:      t.ListenAddr,
				InPort:          f.OutPort,
				TargetAddr:      f.RemoteAddr,
				OutInterface:    t.InterfaceName,
				SpeedLimitMbps:  mbps,
				TLSSecret:       tlsTunnelSecret(outNode.Secret, t.ID),
				FECEnabled:      t.FECEnabled,
				FECDataShards:   t.FECDataShards,
				FECParityShards: t.FECParityShards,
				FECEncrypt:      t.FECEncrypt,
			})
		}
	}
	return rules, nil
}

func tlsTunnelSecret(nodeSecret string, tunnelID int64) string {
	return fmt.Sprintf("%s:tunnel:%d", nodeSecret, tunnelID)
}

// OnFlowReport applies tunnel multipliers/modes, updates counters, and enforces quotas.
func (s *ForwardService) OnFlowReport(nodeID int64, report protocol.FlowReportPayload) error {
	s.flowMu.Lock()
	defer s.flowMu.Unlock()

	now := time.Now()
	hourBucket := now.Format("2006-01-02 15:00")
	dayBucket := now.Format("2006-01-02")

	for _, d := range report.Deltas {
		if d.RuleID <= 0 || (d.InBytes == 0 && d.OutBytes == 0) {
			continue
		}
		var fwd db.Forward
		if err := s.gdb.First(&fwd, d.RuleID).Error; err != nil {
			continue
		}
		var tun db.Tunnel
		if err := s.gdb.First(&tun, fwd.TunnelID).Error; err != nil {
			continue
		}

		ratio := tun.TrafficRatio
		if ratio <= 0 {
			ratio = 1.0
		}
		inAdd := int64(float64(d.InBytes) * ratio)
		outAdd := int64(float64(d.OutBytes) * ratio)
		if tun.FlowMode == db.FlowModeSingle {
			// Single-direction billing counts the larger of upload/download once.
			if inAdd > outAdd {
				outAdd = inAdd
			}
			inAdd = 0
		}

		if inAdd == 0 && outAdd == 0 {
			continue
		}

		_ = s.gdb.Model(&db.Forward{}).Where("id = ?", fwd.ID).Updates(map[string]any{
			"in_flow":  gorm.Expr("in_flow + ?", inAdd),
			"out_flow": gorm.Expr("out_flow + ?", outAdd),
		}).Error

		_ = s.gdb.Model(&db.User{}).Where("id = ?", fwd.UserID).Updates(map[string]any{
			"in_flow":  gorm.Expr("in_flow + ?", inAdd),
			"out_flow": gorm.Expr("out_flow + ?", outAdd),
		}).Error

		_ = s.gdb.Model(&db.UserNode{}).
			Where("user_id = ? AND node_id = ?", fwd.UserID, tun.InNodeID).
			Updates(map[string]any{
				"in_flow":  gorm.Expr("in_flow + ?", inAdd),
				"out_flow": gorm.Expr("out_flow + ?", outAdd),
			}).Error

		// Upsert hourly FlowStat
		stat := db.FlowStat{
			UserID:     fwd.UserID,
			HourBucket: hourBucket,
			InBytes:    inAdd,
			OutBytes:   outAdd,
		}
		_ = s.gdb.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "user_id"}, {Name: "hour_bucket"}},
			DoUpdates: clause.Assignments(map[string]any{
				"in_bytes":  gorm.Expr("in_bytes + ?", inAdd),
				"out_bytes": gorm.Expr("out_bytes + ?", outAdd),
			}),
		}).Create(&stat).Error

		// Upsert daily ForwardFlowStat for monthly charts and top route rankings
		fStat := db.ForwardFlowStat{
			UserID:    fwd.UserID,
			ForwardID: fwd.ID,
			DayBucket: dayBucket,
			InBytes:   inAdd,
			OutBytes:  outAdd,
		}
		_ = s.gdb.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "forward_id"}, {Name: "day_bucket"}},
			DoUpdates: clause.Assignments(map[string]any{
				"in_bytes":   gorm.Expr("in_bytes + ?", inAdd),
				"out_bytes":  gorm.Expr("out_bytes + ?", outAdd),
				"updated_at": now,
			}),
		}).Create(&fStat).Error

		// Check quota limits for non-admin users
		var usr db.User
		if err := s.gdb.First(&usr, fwd.UserID).Error; err == nil && usr.Role != db.RoleAdmin {
			if usr.FlowLimitBytes > 0 && (usr.InFlow+usr.OutFlow) >= usr.FlowLimitBytes {
				log.Printf("[quota] user #%d (%s) exceeded traffic limit, pausing forwards", usr.ID, usr.Username)
				s.PauseUserForwards(usr.ID)
				continue
			}
			if ut, err := s.entryGrant(fwd.UserID, tun); err == nil {
				if ut.FlowLimitBytes > 0 && (ut.InFlow+ut.OutFlow) >= ut.FlowLimitBytes {
					log.Printf("[quota] user #%d exceeded node #%d limit, pausing its forwards", usr.ID, tun.InNodeID)
					s.PauseUserNodeForwards(usr.ID, tun.InNodeID, true)
				}
			}
		}
	}
	return nil
}

// CreateForward validates quotas/ports, persists the forward, and pushes it to node(s).
func (s *ForwardService) CreateForward(userID int64, isAdmin bool, req CreateForwardReq) (*db.Forward, error) {
	req.Name = strings.TrimSpace(req.Name)
	req.RemoteAddr = strings.TrimSpace(req.RemoteAddr)
	if req.Name == "" || req.RemoteAddr == "" || req.TunnelID <= 0 {
		return nil, errors.New("name, tunnel_id, and remote_addr are required")
	}
	if err := validateRemoteAddr(req.RemoteAddr, isAdmin); err != nil {
		return nil, err
	}
	engine, err := normalizeEngine(req.Engine)
	if err != nil {
		return nil, err
	}

	var usr db.User
	if err := s.gdb.First(&usr, userID).Error; err != nil {
		return nil, errors.New("user not found")
	}
	if usr.Status != db.StatusActive {
		return nil, errors.New("account is disabled")
	}
	if !isAdmin {
		if usr.ExpTime > 0 && time.Now().UnixMilli() > usr.ExpTime {
			return nil, errors.New("account has expired")
		}
		if usr.FlowLimitBytes > 0 && (usr.InFlow+usr.OutFlow) >= usr.FlowLimitBytes {
			return nil, errors.New("account traffic quota exceeded")
		}
		var userFwdCount int64
		s.gdb.Model(&db.Forward{}).Where("user_id = ?", userID).Count(&userFwdCount)
		if usr.MaxForwards > 0 && int(userFwdCount) >= usr.MaxForwards {
			return nil, fmt.Errorf("max forwards limit (%d) reached", usr.MaxForwards)
		}
	}

	var tun db.Tunnel
	if err := s.gdb.First(&tun, req.TunnelID).Error; err != nil {
		return nil, errors.New("tunnel not found")
	}
	if tun.Status != db.StatusActive {
		return nil, errors.New("tunnel is disabled")
	}

	if !isAdmin {
		ut, err := s.checkNodeAccess(userID, tun)
		if err != nil {
			return nil, err
		}
		if ut.FlowLimitBytes > 0 && (ut.InFlow+ut.OutFlow) >= ut.FlowLimitBytes {
			return nil, errors.New("node traffic quota exceeded")
		}
		var utFwdCount int64
		s.gdb.Table("forwards").
			Joins("JOIN tunnels ON tunnels.id = forwards.tunnel_id").
			Where("forwards.user_id = ? AND tunnels.in_node_id = ?", userID, tun.InNodeID).
			Count(&utFwdCount)
		if ut.MaxForwards > 0 && int(utFwdCount) >= ut.MaxForwards {
			return nil, fmt.Errorf("node max forwards limit (%d) reached", ut.MaxForwards)
		}
	}

	var inNode db.Node
	if err := s.gdb.First(&inNode, tun.InNodeID).Error; err != nil {
		return nil, errors.New("entry node not found")
	}
	if req.InPort <= 0 {
		picked, err := s.pickRandomFreePort(inNode)
		if err != nil {
			return nil, err
		}
		req.InPort = picked
	} else {
		if req.InPort < inNode.PortStart || req.InPort > inNode.PortEnd {
			return nil, fmt.Errorf("in_port %d outside node allowed range [%d, %d]", req.InPort, inNode.PortStart, inNode.PortEnd)
		}
		if err := s.checkPortFree(inNode.ID, req.InPort, 0); err != nil {
			return nil, err
		}
	}

	outPort := req.OutPort
	if tun.Mux {
		outPort = 0 // mux tunnels share the tunnel's own exit port
	} else if tun.Type == protocol.TunnelTypeTLSTunnel {
		var outNode db.Node
		if err := s.gdb.First(&outNode, tun.OutNodeID).Error; err != nil {
			return nil, errors.New("exit node not found")
		}
		if outPort <= 0 {
			picked, err := s.pickFreePort(outNode, req.InPort)
			if err != nil {
				return nil, err
			}
			outPort = picked
		} else {
			if outPort < outNode.PortStart || outPort > outNode.PortEnd {
				return nil, fmt.Errorf("out_port %d outside exit node range [%d, %d]", outPort, outNode.PortStart, outNode.PortEnd)
			}
			if err := s.checkPortFree(outNode.ID, outPort, 0); err != nil {
				return nil, err
			}
		}
	} else {
		outPort = 0
	}

	fwd := db.Forward{
		UserID:     userID,
		Name:       req.Name,
		TunnelID:   tun.ID,
		InPort:     req.InPort,
		OutPort:    outPort,
		RemoteAddr: req.RemoteAddr,
		Engine:     engine,
		Status:     db.StatusActive,
	}
	if err := s.gdb.Create(&fwd).Error; err != nil {
		return nil, err
	}

	if err := s.pushForwardRule(fwd, tun); err != nil {
		// Rollback DB entry if live push failed while node is online (or keep if offline? Better to return clear error if push failed)
		s.gdb.Delete(&fwd)
		return nil, err
	}
	return &fwd, nil
}

// UpdateForward modifies an existing forward and reconciles it on the agent(s).
func (s *ForwardService) UpdateForward(userID int64, isAdmin bool, id int64, req UpdateForwardReq) (*db.Forward, error) {
	var fwd db.Forward
	if err := s.gdb.First(&fwd, id).Error; err != nil {
		return nil, errors.New("forward not found")
	}
	if !isAdmin && fwd.UserID != userID {
		return nil, errors.New("forbidden")
	}

	req.Name = strings.TrimSpace(req.Name)
	req.RemoteAddr = strings.TrimSpace(req.RemoteAddr)
	if req.Name == "" || req.RemoteAddr == "" || req.InPort <= 0 {
		return nil, errors.New("name, in_port, and remote_addr are required")
	}
	if err := validateRemoteAddr(req.RemoteAddr, isAdmin); err != nil {
		return nil, err
	}
	engine, err := normalizeEngine(req.Engine)
	if err != nil {
		return nil, err
	}

	tunnelID := req.TunnelID
	if tunnelID <= 0 {
		tunnelID = fwd.TunnelID
	}
	var oldTun, newTun db.Tunnel
	if err := s.gdb.First(&oldTun, fwd.TunnelID).Error; err != nil {
		return nil, errors.New("original tunnel not found")
	}
	if err := s.gdb.First(&newTun, tunnelID).Error; err != nil {
		return nil, errors.New("target tunnel not found")
	}
	var inNode db.Node
	if err := s.gdb.First(&inNode, newTun.InNodeID).Error; err != nil {
		return nil, errors.New("entry node not found")
	}
	if req.InPort < inNode.PortStart || req.InPort > inNode.PortEnd {
		return nil, fmt.Errorf("in_port %d outside node allowed range [%d, %d]", req.InPort, inNode.PortStart, inNode.PortEnd)
	}
	if err := s.checkPortFree(inNode.ID, req.InPort, fwd.ID); err != nil {
		return nil, err
	}

	outPort := req.OutPort
	if newTun.Mux {
		outPort = 0
	} else if newTun.Type == protocol.TunnelTypeTLSTunnel {
		var outNode db.Node
		if err := s.gdb.First(&outNode, newTun.OutNodeID).Error; err != nil {
			return nil, errors.New("exit node not found")
		}
		if outPort <= 0 {
			if fwd.OutPort > 0 && oldTun.OutNodeID == newTun.OutNodeID {
				outPort = fwd.OutPort
			} else {
				picked, err := s.pickFreePort(outNode, req.InPort)
				if err != nil {
					return nil, err
				}
				outPort = picked
			}
		}
	} else {
		outPort = 0
	}

	// Remove from old nodes if tunnel switched
	if oldTun.ID != newTun.ID {
		s.deleteForwardFromNodes(fwd, oldTun)
	}

	fwd.Name = req.Name
	fwd.TunnelID = newTun.ID
	fwd.InPort = req.InPort
	fwd.OutPort = outPort
	fwd.RemoteAddr = req.RemoteAddr
	fwd.Engine = engine
	if err := s.gdb.Save(&fwd).Error; err != nil {
		return nil, err
	}

	if fwd.Status == db.StatusActive {
		if err := s.pushForwardRule(fwd, newTun); err != nil {
			return &fwd, err
		}
	}
	return &fwd, nil
}

// DeleteForward removes a forward from both agents and the database.
func (s *ForwardService) DeleteForward(userID int64, isAdmin bool, id int64) error {
	var fwd db.Forward
	if err := s.gdb.First(&fwd, id).Error; err != nil {
		return errors.New("forward not found")
	}
	if !isAdmin && fwd.UserID != userID {
		return errors.New("forbidden")
	}
	var tun db.Tunnel
	if err := s.gdb.First(&tun, fwd.TunnelID).Error; err == nil {
		s.deleteForwardFromNodes(fwd, tun)
	}
	return s.gdb.Delete(&fwd).Error
}

// ToggleForward pauses or resumes a forward rule.
func (s *ForwardService) ToggleForward(userID int64, isAdmin bool, id int64) (*db.Forward, error) {
	var fwd db.Forward
	if err := s.gdb.First(&fwd, id).Error; err != nil {
		return nil, errors.New("forward not found")
	}
	if !isAdmin && fwd.UserID != userID {
		return nil, errors.New("forbidden")
	}
	var tun db.Tunnel
	if err := s.gdb.First(&tun, fwd.TunnelID).Error; err != nil {
		return nil, errors.New("tunnel not found")
	}

	if fwd.Status == db.StatusActive {
		fwd.Status = db.StatusDisabled
		_ = s.gdb.Model(&fwd).Update("status", db.StatusDisabled).Error
		s.deleteForwardFromNodes(fwd, tun)
		return &fwd, nil
	}

	// Resume checks for non-admin users
	if !isAdmin {
		var usr db.User
		if err := s.gdb.First(&usr, fwd.UserID).Error; err == nil {
			if usr.Status != db.StatusActive || (usr.ExpTime > 0 && time.Now().UnixMilli() > usr.ExpTime) {
				return nil, errors.New("account expired or disabled")
			}
			if usr.FlowLimitBytes > 0 && (usr.InFlow+usr.OutFlow) >= usr.FlowLimitBytes {
				return nil, errors.New("account traffic quota exceeded")
			}
		}
		ut, err := s.checkNodeAccess(fwd.UserID, tun)
		if err != nil {
			return nil, err
		}
		if ut.FlowLimitBytes > 0 && (ut.InFlow+ut.OutFlow) >= ut.FlowLimitBytes {
			return nil, errors.New("node traffic quota exceeded")
		}
	}

	fwd.Status = db.StatusActive
	if err := s.pushForwardRule(fwd, tun); err != nil {
		return nil, err
	}
	_ = s.gdb.Model(&fwd).Update("status", db.StatusActive).Error
	return &fwd, nil
}

// DiagnoseForward sends a TCP latency probe request to the forwarding node.
func (s *ForwardService) DiagnoseForward(userID int64, isAdmin bool, id int64) (*protocol.DiagnoseResult, error) {
	var fwd db.Forward
	if err := s.gdb.First(&fwd, id).Error; err != nil {
		return nil, errors.New("forward not found")
	}
	if !isAdmin && fwd.UserID != userID {
		return nil, errors.New("forbidden")
	}
	var tun db.Tunnel
	if err := s.gdb.First(&tun, fwd.TunnelID).Error; err != nil {
		return nil, errors.New("tunnel not found")
	}

	probeWith := func(nodeID int64, target, mode string, ruleID int64) ([]protocol.DiagnoseTargetResult, error) {
		resp, err := s.hub.SendRPC(nodeID, protocol.TypeDiagnose, protocol.DiagnoseRequest{
			TargetAddr: target,
			TimeoutMs:  3000,
			Mode:       mode,
			RuleID:     ruleID,
		}, 8*time.Second)
		if err != nil {
			return nil, err
		}
		var r protocol.DiagnoseResult
		if err := resp.DecodePayload(&r); err != nil {
			return nil, err
		}
		return r.Results, nil
	}
	probe := func(nodeID int64, target string) ([]protocol.DiagnoseTargetResult, error) {
		return probeWith(nodeID, target, "", 0)
	}
	failed := func(target, segment, label string, err error) protocol.DiagnoseTargetResult {
		return protocol.DiagnoseTargetResult{Target: target, Segment: segment, Label: label, Error: err.Error()}
	}

	// Direct forward: a single hop, entry node -> target.
	if tun.Type != protocol.TunnelTypeTLSTunnel || tun.OutNodeID <= 0 {
		res, err := probe(tun.InNodeID, fwd.RemoteAddr)
		if err != nil {
			return nil, err
		}
		for i := range res {
			res[i].Segment = "entry_target"
			res[i].Label = "入口 → 目标"
		}
		return &protocol.DiagnoseResult{Results: res, CheckedAt: time.Now()}, nil
	}

	// Tunnel: measure both hops -- entry -> exit tunnel port, and exit -> target.
	var outNode db.Node
	if err := s.gdb.First(&outNode, tun.OutNodeID).Error; err != nil {
		return nil, errors.New("exit node not found")
	}
	exitPort := fwd.OutPort
	if tun.Mux {
		exitPort = tun.OutPort
	}
	tunnelAddr := net.JoinHostPort(FirstHost(outNode.ServerIP), strconv.Itoa(exitPort))
	out := &protocol.DiagnoseResult{CheckedAt: time.Now()}

	// FEC tunnels: ask the entry agent for a real in-tunnel RTT (KCP+FEC echo). Agents that
	// predate this reply with a plain TCP probe instead, handled by the estimate below.
	seg1Mode := ""
	if tun.FECEnabled {
		seg1Mode = "tunnel"
	}
	if seg1, err := probeWith(tun.InNodeID, tunnelAddr, seg1Mode, fwd.ID); err != nil {
		out.Results = append(out.Results, failed(tunnelAddr, "entry_exit", "入口 → 出口", err))
	} else {
		for _, r := range seg1 {
			r.Segment, r.Label = "entry_exit", "入口 → 出口"
			// KCP+FEC tunnels listen on UDP, so a TCP probe is refused; a refusal still
			// proves the exit host answered, and its timing approximates the RTT.
			if tun.FECEnabled && r.Note == "" && !r.Reachable && strings.Contains(strings.ToLower(r.Error), "refused") {
				r.Reachable, r.Error = true, ""
				r.Note = "UDP 隧道端口，按 TCP 拒绝包估算 RTT"
			}
			out.Results = append(out.Results, r)
		}
	}
	if seg2, err := probe(tun.OutNodeID, fwd.RemoteAddr); err != nil {
		out.Results = append(out.Results, failed(fwd.RemoteAddr, "exit_target", "出口 → 目标", err))
	} else {
		for _, r := range seg2 {
			r.Segment, r.Label = "exit_target", "出口 → 目标"
			out.Results = append(out.Results, r)
		}
	}
	return out, nil
}

// PauseUserForwards pauses all active forwards owned by userID and removes them from agents.
func (s *ForwardService) PauseUserForwards(userID int64) {
	var fwds []db.Forward
	if err := s.gdb.Where("user_id = ? AND status = ?", userID, db.StatusActive).Find(&fwds).Error; err != nil || len(fwds) == 0 {
		return
	}
	_ = s.gdb.Model(&db.Forward{}).Where("user_id = ? AND status = ?", userID, db.StatusActive).Update("status", db.StatusDisabled).Error
	for _, f := range fwds {
		var tun db.Tunnel
		if err := s.gdb.First(&tun, f.TunnelID).Error; err == nil {
			s.deleteForwardFromNodes(f, tun)
		}
	}
}

// PauseUserTunnelForwards pauses all active forwards for userID on tunnelID.
func (s *ForwardService) PauseUserTunnelForwards(userID, tunnelID int64) {
	var fwds []db.Forward
	if err := s.gdb.Where("user_id = ? AND tunnel_id = ? AND status = ?", userID, tunnelID, db.StatusActive).Find(&fwds).Error; err != nil || len(fwds) == 0 {
		return
	}
	_ = s.gdb.Model(&db.Forward{}).Where("user_id = ? AND tunnel_id = ? AND status = ?", userID, tunnelID, db.StatusActive).Update("status", db.StatusDisabled).Error
	var tun db.Tunnel
	if err := s.gdb.First(&tun, tunnelID).Error; err == nil {
		for _, f := range fwds {
			s.deleteForwardFromNodes(f, tun)
		}
	}
}

// ResyncNode pushes a full sync_rules snapshot to nodeID if it is currently online.
func (s *ForwardService) ResyncNode(nodeID int64) {
	if !s.hub.IsOnline(nodeID) {
		return
	}
	rules, err := s.BuildRulesForNode(nodeID)
	if err != nil {
		return
	}
	_ = s.hub.SendAsync(nodeID, protocol.TypeSyncRules, protocol.SyncRulesPayload{Rules: rules})
}

func (s *ForwardService) pushForwardRule(fwd db.Forward, tun db.Tunnel) error {
	var mbps int
	if ut, err := s.entryGrant(fwd.UserID, tun); err == nil && ut.SpeedLimitID > 0 {
		var sl db.SpeedLimit
		if err := s.gdb.First(&sl, ut.SpeedLimitID).Error; err == nil && sl.Status == db.StatusActive {
			mbps = sl.SpeedMbps
		}
	}

	if tun.Type == protocol.TunnelTypeTLSTunnel {
		var outNode db.Node
		if err := s.gdb.First(&outNode, tun.OutNodeID).Error; err != nil {
			return errors.New("exit node not found")
		}
		if tun.Mux {
			return s.pushMuxForward(fwd, tun, outNode, mbps)
		}
		if !s.hub.IsOnline(tun.InNodeID) || !s.hub.IsOnline(tun.OutNodeID) {
			return errors.New("both entry and exit nodes must be online for TLS tunnel")
		}
		secret := tlsTunnelSecret(outNode.Secret, tun.ID)

		exitRule := protocol.ForwardRule{
			ID:              -fwd.ID,
			Name:            fwd.Name + " (exit)",
			Engine:          protocol.EngineUserspace,
			Protocol:        tun.Protocol,
			TunnelType:      protocol.TunnelTypeTLSTunnel,
			Role:            protocol.RoleExit,
			ListenAddr:      tun.ListenAddr,
			InPort:          fwd.OutPort,
			TargetAddr:      fwd.RemoteAddr,
			OutInterface:    tun.InterfaceName,
			SpeedLimitMbps:  mbps,
			TLSSecret:       secret,
			FECEnabled:      tun.FECEnabled,
			FECDataShards:   tun.FECDataShards,
			FECParityShards: tun.FECParityShards,
			FECEncrypt:      tun.FECEncrypt,
		}
		if _, err := s.hub.SendRPC(tun.OutNodeID, protocol.TypeApplyRule, exitRule, 10*time.Second); err != nil {
			return fmt.Errorf("exit node apply failed: %w", err)
		}

		entryRule := protocol.ForwardRule{
			ID:              fwd.ID,
			Name:            fwd.Name,
			Engine:          protocol.EngineUserspace,
			Protocol:        tun.Protocol,
			TunnelType:      protocol.TunnelTypeTLSTunnel,
			Role:            protocol.RoleEntry,
			ListenAddr:      tun.ListenAddr,
			InPort:          fwd.InPort,
			TargetAddr:      net.JoinHostPort(FirstHost(outNode.ServerIP), strconv.Itoa(fwd.OutPort)),
			OutInterface:    tun.InterfaceName,
			SpeedLimitMbps:  mbps,
			TLSServerName:   FirstHost(outNode.ServerIP),
			TLSSecret:       secret,
			FECEnabled:      tun.FECEnabled,
			FECDataShards:   tun.FECDataShards,
			FECParityShards: tun.FECParityShards,
			FECEncrypt:      tun.FECEncrypt,
		}
		if _, err := s.hub.SendRPC(tun.InNodeID, protocol.TypeApplyRule, entryRule, 10*time.Second); err != nil {
			_, _ = s.hub.SendRPC(tun.OutNodeID, protocol.TypeDeleteRule, protocol.DeleteRulePayload{RuleID: -fwd.ID}, 5*time.Second)
			return fmt.Errorf("entry node apply failed: %w", err)
		}
		return nil
	}

	if !s.hub.IsOnline(tun.InNodeID) {
		return fmt.Errorf("entry node #%d is offline", tun.InNodeID)
	}
	rule := protocol.ForwardRule{
		ID:             fwd.ID,
		Name:           fwd.Name,
		Engine:         effectiveEngine(fwd, tun),
		Protocol:       tun.Protocol,
		TunnelType:     protocol.TunnelTypePortForward,
		Role:           protocol.RoleDirect,
		ListenAddr:     tun.ListenAddr,
		InPort:         fwd.InPort,
		TargetAddr:     fwd.RemoteAddr,
		OutInterface:   tun.InterfaceName,
		SpeedLimitMbps: mbps,
	}
	if _, err := s.hub.SendRPC(tun.InNodeID, protocol.TypeApplyRule, rule, 10*time.Second); err != nil {
		return fmt.Errorf("apply rule on node #%d: %w", tun.InNodeID, err)
	}
	return nil
}

func (s *ForwardService) deleteForwardFromNodes(fwd db.Forward, tun db.Tunnel) {
	if s.hub.IsOnline(tun.InNodeID) {
		_, _ = s.hub.SendRPC(tun.InNodeID, protocol.TypeDeleteRule, protocol.DeleteRulePayload{RuleID: fwd.ID}, 5*time.Second)
	}
	if tun.Type == protocol.TunnelTypeTLSTunnel && tun.OutNodeID > 0 && s.hub.IsOnline(tun.OutNodeID) {
		if tun.Mux {
			// the exit rule is shared: remove it only when no other active forward uses the tunnel
			if s.otherActiveForwards(tun.ID, fwd.ID) == 0 {
				_, _ = s.hub.SendRPC(tun.OutNodeID, protocol.TypeDeleteRule, protocol.DeleteRulePayload{RuleID: muxExitRuleID(tun.ID)}, 5*time.Second)
			}
		} else {
			_, _ = s.hub.SendRPC(tun.OutNodeID, protocol.TypeDeleteRule, protocol.DeleteRulePayload{RuleID: -fwd.ID}, 5*time.Second)
		}
	}
}

func (s *ForwardService) checkPortFree(nodeID int64, port int, excludeFwdID int64) error {
	return s.checkPortFreeFull(nodeID, port, excludeFwdID, 0)
}

// checkPortFreeExcludingTunnel is checkPortFree for a tunnel-level exit port: the tunnel being
// edited may keep its own port.
func (s *ForwardService) checkPortFreeExcludingTunnel(nodeID int64, port int, excludeTunnelID int64) error {
	return s.checkPortFreeFull(nodeID, port, 0, excludeTunnelID)
}

func (s *ForwardService) checkPortFreeFull(nodeID int64, port int, excludeFwdID, excludeTunnelID int64) error {
	var tunPorts int64
	if err := s.gdb.Model(&db.Tunnel{}).
		Where("id <> ? AND mux = ? AND out_node_id = ? AND out_port = ?", excludeTunnelID, true, nodeID, port).
		Count(&tunPorts).Error; err != nil {
		return err
	}
	if tunPorts > 0 {
		return fmt.Errorf("port %d is already used as a shared tunnel exit port on node #%d", port, nodeID)
	}
	var count int64
	err := s.gdb.Table("forwards").
		Joins("JOIN tunnels ON tunnels.id = forwards.tunnel_id").
		Where("forwards.id <> ? AND ((tunnels.in_node_id = ? AND forwards.in_port = ?) OR (tunnels.out_node_id = ? AND tunnels.type = ? AND forwards.out_port = ?))",
			excludeFwdID, nodeID, port, nodeID, protocol.TunnelTypeTLSTunnel, port).
		Count(&count).Error
	if err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("port %d is already in use on node #%d", port, nodeID)
	}
	return nil
}

func (s *ForwardService) pickRandomFreePort(node db.Node) (int, error) {
	span := node.PortEnd - node.PortStart + 1
	if span <= 0 {
		return 0, fmt.Errorf("invalid node port range [%d, %d]", node.PortStart, node.PortEnd)
	}
	for i := 0; i < 64; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(span)))
		if err != nil {
			break
		}
		p := node.PortStart + int(n.Int64())
		if err := s.checkPortFree(node.ID, p, 0); err == nil {
			return p, nil
		}
	}
	return s.pickFreePort(node, node.PortStart)
}

func (s *ForwardService) pickFreePort(node db.Node, preferred int) (int, error) {
	if preferred >= node.PortStart && preferred <= node.PortEnd {
		if err := s.checkPortFree(node.ID, preferred, 0); err == nil {
			return preferred, nil
		}
	}
	for p := node.PortStart; p <= node.PortEnd; p++ {
		if err := s.checkPortFree(node.ID, p, 0); err == nil {
			return p, nil
		}
	}
	return 0, fmt.Errorf("no free ports available on node #%d in [%d, %d]", node.ID, node.PortStart, node.PortEnd)
}
