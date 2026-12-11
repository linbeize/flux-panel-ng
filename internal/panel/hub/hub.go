package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"flux-panel-ng/internal/panel/db"
	"flux-panel-ng/internal/protocol"

	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

// AgentHandler bridges agent connection lifecycle events with panel business services.
type AgentHandler interface {
	OnAgentAuthenticated(nodeID int64) ([]protocol.ForwardRule, error)
	OnFlowReport(nodeID int64, report protocol.FlowReportPayload) error
}

// LiveNodeMetrics holds the latest in-memory host & bandwidth telemetry for an online node.
type LiveNodeMetrics struct {
	NodeID         int64     `json:"node_id"`
	CPUPercent     float64   `json:"cpu_percent"`
	MemUsedBytes   uint64    `json:"mem_used_bytes"`
	MemTotalBytes  uint64    `json:"mem_total_bytes"`
	DiskUsedBytes  uint64    `json:"disk_used_bytes"`
	DiskTotalBytes uint64    `json:"disk_total_bytes"`
	Load1          float64   `json:"load1"`
	ActiveConns    int       `json:"active_conns"`
	NetRxBps       uint64    `json:"net_rx_bps"`
	NetTxBps       uint64    `json:"net_tx_bps"`
	FwdInBps       uint64    `json:"fwd_in_bps"`
	FwdOutBps      uint64    `json:"fwd_out_bps"`
	History        []uint64  `json:"history"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// LiveRuleMetrics holds real-time speed and active connections for a forward rule.
type LiveRuleMetrics struct {
	RuleID      int64     `json:"rule_id"`
	NodeID      int64     `json:"node_id"`
	InBps       uint64    `json:"in_bps"`
	OutBps      uint64    `json:"out_bps"`
	ActiveConns int       `json:"active_conns"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Hub manages live WebSocket connections from flux-agent nodes.
type Hub struct {
	gdb      *gorm.DB
	handler  AgentHandler
	upgrader websocket.Upgrader

	mu          sync.RWMutex
	conns       map[int64]*agentConn
	nodeMetrics map[int64]*LiveNodeMetrics
	ruleMetrics map[int64]LiveRuleMetrics
	rpcSeq      atomic.Uint64
}

type agentConn struct {
	nodeID    int64
	ws        *websocket.Conn
	writeMu   sync.Mutex
	pendingMu sync.Mutex
	pending   map[string]chan protocol.Message
}

// NewHub constructs a WebSocket Hub.
func NewHub(gdb *gorm.DB) *Hub {
	return &Hub{
		gdb:         gdb,
		conns:       make(map[int64]*agentConn),
		nodeMetrics: make(map[int64]*LiveNodeMetrics),
		ruleMetrics: make(map[int64]LiveRuleMetrics),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}
}

// SetHandler binds the AgentHandler after service initialization.
func (h *Hub) SetHandler(handler AgentHandler) {
	h.handler = handler
}

// IsOnline reports whether a node currently has an active WebSocket session.
func (h *Hub) IsOnline(nodeID int64) bool {
	h.mu.RLock()
	_, ok := h.conns[nodeID]
	h.mu.RUnlock()
	return ok
}

// OnlineCount returns the number of currently connected nodes.
func (h *Hub) OnlineCount() int {
	h.mu.RLock()
	n := len(h.conns)
	h.mu.RUnlock()
	return n
}

// SendRPC sends a request to a connected node and waits for a matching reply by message ID.
func (h *Hub) SendRPC(nodeID int64, msgType string, payload any, timeout time.Duration) (protocol.Message, error) {
	h.mu.RLock()
	ac, ok := h.conns[nodeID]
	h.mu.RUnlock()
	if !ok {
		return protocol.Message{}, fmt.Errorf("node #%d is offline", nodeID)
	}

	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	id := fmt.Sprintf("rpc-%d", h.rpcSeq.Add(1))
	msg, err := protocol.NewMessage(id, msgType, payload)
	if err != nil {
		return protocol.Message{}, err
	}

	ch := make(chan protocol.Message, 1)
	ac.pendingMu.Lock()
	ac.pending[id] = ch
	ac.pendingMu.Unlock()

	defer func() {
		ac.pendingMu.Lock()
		delete(ac.pending, id)
		ac.pendingMu.Unlock()
	}()

	if err := ac.writeJSON(msg); err != nil {
		return protocol.Message{}, fmt.Errorf("send %s to node #%d: %w", msgType, nodeID, err)
	}

	select {
	case resp := <-ch:
		if resp.Error != "" {
			return resp, errors.New(resp.Error)
		}
		return resp, nil
	case <-time.After(timeout):
		return protocol.Message{}, fmt.Errorf("rpc %s to node #%d timed out", msgType, nodeID)
	}
}

// SendAsync pushes a one-way message (such as sync_rules) without blocking on a reply.
func (h *Hub) SendAsync(nodeID int64, msgType string, payload any) error {
	h.mu.RLock()
	ac, ok := h.conns[nodeID]
	h.mu.RUnlock()
	if !ok {
		return fmt.Errorf("node #%d is offline", nodeID)
	}
	msg, err := protocol.NewMessage("", msgType, payload)
	if err != nil {
		return err
	}
	return ac.writeJSON(msg)
}

func (ac *agentConn) writeJSON(msg protocol.Message) error {
	ac.writeMu.Lock()
	defer ac.writeMu.Unlock()
	_ = ac.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return ac.ws.WriteJSON(msg)
}

// ServeWS handles incoming WebSocket connections from flux-agent.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	ws, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()

	// Expect auth message within 10s
	_ = ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	var authMsg protocol.Message
	if err := ws.ReadJSON(&authMsg); err != nil || authMsg.Type != protocol.TypeAuth {
		_ = ws.WriteJSON(protocol.Message{Type: protocol.TypeAuthOK, Error: "expected auth message"})
		return
	}
	_ = ws.SetReadDeadline(time.Time{})

	var authPayload protocol.AuthPayload
	if err := authMsg.DecodePayload(&authPayload); err != nil || strings.TrimSpace(authPayload.Secret) == "" {
		_ = ws.WriteJSON(protocol.Message{ID: authMsg.ID, Type: protocol.TypeAuthOK, Error: "invalid auth payload"})
		return
	}

	var node db.Node
	if err := h.gdb.Where("secret = ?", authPayload.Secret).First(&node).Error; err != nil {
		_ = ws.WriteJSON(protocol.Message{ID: authMsg.ID, Type: protocol.TypeAuthOK, Error: "invalid node secret"})
		return
	}

	remoteIP := extractClientIP(r)
	enginesBytes, _ := json.Marshal(authPayload.System.SupportedEngines)
	now := time.Now()
	updates := map[string]any{
		"status":          db.StatusActive,
		"ip":              remoteIP,
		"version":         authPayload.System.Version,
		"os":              authPayload.System.OS,
		"arch":            authPayload.System.Arch,
		"kernel":          authPayload.System.Kernel,
		"engines_json":    string(enginesBytes),
		"nftables_ready":  authPayload.System.NftablesReady,
		"tc_ready":        authPayload.System.TCReady,
		"ebpf_ready":      authPayload.System.EBPFBTFReady,
		"mem_total_bytes": authPayload.System.MemTotalBytes,
		"mem_used_bytes":  authPayload.System.MemUsedBytes,
		"uptime_seconds":  authPayload.System.UptimeSeconds,
		"last_seen_at":    &now,
	}
	_ = h.gdb.Model(&db.Node{}).Where("id = ?", node.ID).Updates(updates).Error

	ac := &agentConn{
		nodeID:  node.ID,
		ws:      ws,
		pending: make(map[string]chan protocol.Message),
	}

	// Replace any stale connection for this node ID
	h.mu.Lock()
	old := h.conns[node.ID]
	h.conns[node.ID] = ac
	h.mu.Unlock()
	if old != nil && old.ws != ws {
		_ = old.ws.Close()
	}

	defer func() {
		h.mu.Lock()
		isCurrent := h.conns[node.ID] == ac
		if isCurrent {
			delete(h.conns, node.ID)
			delete(h.nodeMetrics, node.ID)
			for rID, rm := range h.ruleMetrics {
				if rm.NodeID == node.ID {
					delete(h.ruleMetrics, rID)
				}
			}
		}
		h.mu.Unlock()
		if isCurrent {
			_ = h.gdb.Model(&db.Node{}).Where("id = ?", node.ID).Update("status", db.StatusDisabled).Error
			log.Printf("[hub] node #%d (%s) disconnected", node.ID, node.Name)
		}
	}()

	okMsg, _ := protocol.NewMessage(authMsg.ID, protocol.TypeAuthOK, protocol.AuthOKPayload{
		NodeID:   node.ID,
		NodeName: node.Name,
	})
	if err := ac.writeJSON(okMsg); err != nil {
		return
	}
	log.Printf("[hub] node #%d (%s) authenticated from %s (engines=%s)", node.ID, node.Name, remoteIP, string(enginesBytes))

	if h.handler != nil {
		if rules, err := h.handler.OnAgentAuthenticated(node.ID); err == nil {
			_ = h.SendAsync(node.ID, protocol.TypeSyncRules, protocol.SyncRulesPayload{Rules: rules})
		} else {
			log.Printf("[hub] load rules for node #%d failed: %v", node.ID, err)
		}
	}

	for {
		var msg protocol.Message
		if err := ws.ReadJSON(&msg); err != nil {
			return
		}

		// Deliver RPC responses first
		if msg.ID != "" && (msg.Type == protocol.TypeAck || msg.Type == protocol.TypeDiagnoseResult || msg.Type == protocol.TypeTracerouteResult) {
			ac.pendingMu.Lock()
			ch, waiting := ac.pending[msg.ID]
			ac.pendingMu.Unlock()
			if waiting {
				select {
				case ch <- msg:
				default:
				}
				continue
			}
		}

		switch msg.Type {
		case protocol.TypeHeartbeat:
			var hb protocol.HeartbeatPayload
			_ = msg.DecodePayload(&hb)
			t := time.Now()
			_ = h.gdb.Model(&db.Node{}).Where("id = ?", node.ID).Updates(map[string]any{
				"mem_total_bytes": hb.MemTotalBytes,
				"mem_used_bytes":  hb.MemUsedBytes,
				"uptime_seconds":  hb.UptimeSeconds,
				"last_seen_at":    &t,
			}).Error
			h.recordHeartbeatMetrics(node.ID, hb, t)
			ack, _ := protocol.NewMessage(msg.ID, protocol.TypeHeartbeatAck, nil)
			_ = ac.writeJSON(ack)
		case protocol.TypeFlowReport:
			var report protocol.FlowReportPayload
			if err := msg.DecodePayload(&report); err == nil {
				h.recordFlowMetrics(node.ID, report)
				if h.handler != nil {
					if err := h.handler.OnFlowReport(node.ID, report); err != nil {
						log.Printf("[hub] process flow report for node #%d: %v", node.ID, err)
					}
				}
			}
		}
	}
}

func (h *Hub) recordHeartbeatMetrics(nodeID int64, hb protocol.HeartbeatPayload, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m, ok := h.nodeMetrics[nodeID]
	if !ok {
		m = &LiveNodeMetrics{NodeID: nodeID}
		h.nodeMetrics[nodeID] = m
	}
	m.CPUPercent = hb.CPUPercent
	m.MemUsedBytes = hb.MemUsedBytes
	m.MemTotalBytes = hb.MemTotalBytes
	m.DiskUsedBytes = hb.DiskUsedBytes
	m.DiskTotalBytes = hb.DiskTotalBytes
	m.Load1 = hb.Load1
	m.ActiveConns = hb.ActiveConns
	m.NetRxBps = hb.NetRxBps
	m.NetTxBps = hb.NetTxBps
	m.UpdatedAt = now

	totalSample := m.NetRxBps + m.NetTxBps + m.FwdInBps + m.FwdOutBps
	m.History = append(m.History, totalSample)
	if len(m.History) > 20 {
		m.History = m.History[len(m.History)-20:]
	}
}

func (h *Hub) recordFlowMetrics(nodeID int64, report protocol.FlowReportPayload) {
	now := time.Now()
	h.mu.Lock()
	defer h.mu.Unlock()

	var fwdIn, fwdOut uint64
	var conns int
	for _, d := range report.Deltas {
		if d.RuleID <= 0 {
			continue
		}
		h.ruleMetrics[d.RuleID] = LiveRuleMetrics{
			RuleID:      d.RuleID,
			NodeID:      nodeID,
			InBps:       d.InBps,
			OutBps:      d.OutBps,
			ActiveConns: d.ActiveConns,
			UpdatedAt:   now,
		}
		fwdIn += d.InBps
		fwdOut += d.OutBps
		conns += d.ActiveConns
	}
	m, ok := h.nodeMetrics[nodeID]
	if !ok {
		m = &LiveNodeMetrics{NodeID: nodeID}
		h.nodeMetrics[nodeID] = m
	}
	m.FwdInBps = fwdIn
	m.FwdOutBps = fwdOut
	if conns > 0 {
		m.ActiveConns = conns
	}
	m.UpdatedAt = now
}

// GetAllNodeMetrics returns a snapshot copy of live telemetry for all online nodes.
func (h *Hub) GetAllNodeMetrics() map[int64]LiveNodeMetrics {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make(map[int64]LiveNodeMetrics, len(h.nodeMetrics))
	for id, m := range h.nodeMetrics {
		cp := *m
		if len(m.History) > 0 {
			cp.History = append([]uint64(nil), m.History...)
		}
		out[id] = cp
	}
	return out
}

// GetAllRuleMetrics returns a snapshot copy of live rule speeds across online nodes.
func (h *Hub) GetAllRuleMetrics() map[int64]LiveRuleMetrics {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make(map[int64]LiveRuleMetrics, len(h.ruleMetrics))
	for id, m := range h.ruleMetrics {
		out[id] = m
	}
	return out
}

func extractClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
