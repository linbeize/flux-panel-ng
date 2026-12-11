package client

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"flux-panel-ng/internal/agent/engine"
	"flux-panel-ng/internal/agent/sysinfo"
	"flux-panel-ng/internal/protocol"

	"github.com/gorilla/websocket"
)

// Client manages the WebSocket connection from flux-agent to flux-panel,
// handles rule lifecycle RPCs, heartbeats, and periodic traffic delta reports.
type Client struct {
	panelURL string
	secret   string
	mgr      *engine.Manager
}

// NewClient creates a new agent WebSocket client.
func NewClient(panelURL, secret string, mgr *engine.Manager) *Client {
	return &Client{
		panelURL: panelURL,
		secret:   secret,
		mgr:      mgr,
	}
}

// Run connects to the panel with exponential backoff until ctx is cancelled.
func (c *Client) Run(ctx context.Context) error {
	backoff := time.Second
	const maxBackoff = 30 * time.Second

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		wsURL, err := normalizeWSURL(c.panelURL)
		if err != nil {
			return err
		}

		connStart := time.Now()
		err = c.connectAndServe(ctx, wsURL)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Since(connStart) > 30*time.Second {
			backoff = time.Second
		}
		log.Printf("[agent] disconnected from panel (%v); reconnecting in %s...", err, backoff)

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (c *Client) connectAndServe(ctx context.Context, wsURL string) error {
	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}
	conn, _, err := dialer.DialContext(ctx, wsURL, http.Header{})
	if err != nil {
		return fmt.Errorf("dial %s: %w", wsURL, err)
	}
	defer conn.Close()

	var writeMu sync.Mutex
	sendMsg := func(msg protocol.Message) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(msg)
	}

	// Authenticate immediately
	authMsg, err := protocol.NewMessage("auth-1", protocol.TypeAuth, protocol.AuthPayload{
		Secret: c.secret,
		System: sysinfo.Collect(c.mgr),
	})
	if err != nil {
		return err
	}
	if err := sendMsg(authMsg); err != nil {
		return fmt.Errorf("send auth: %w", err)
	}

	var authResp protocol.Message
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	if err := conn.ReadJSON(&authResp); err != nil {
		return fmt.Errorf("read auth response: %w", err)
	}
	_ = conn.SetReadDeadline(time.Time{})
	if authResp.Error != "" {
		return fmt.Errorf("auth rejected: %s", authResp.Error)
	}
	if authResp.Type != protocol.TypeAuthOK {
		return fmt.Errorf("unexpected auth response type %q", authResp.Type)
	}
	var okPayload protocol.AuthOKPayload
	_ = authResp.DecodePayload(&okPayload)
	log.Printf("[agent] connected to panel as node #%d (%s)", okPayload.NodeID, okPayload.NodeName)

	sessionCtx, cancelSession := context.WithCancel(ctx)
	defer cancelSession()

	go func() {
		<-sessionCtx.Done()
		_ = conn.Close()
	}()

	var activeConnsMu sync.Mutex
	lastActiveConns := 0
	lastActiveRules := make(map[int64]bool)

	// Heartbeat loop (5s)
	go func() {
		// Send initial heartbeat shortly after auth so monitor metrics appear immediately
		sendHB := func() error {
			activeConnsMu.Lock()
			conns := lastActiveConns
			activeConnsMu.Unlock()
			hb, _ := protocol.NewMessage("", protocol.TypeHeartbeat, sysinfo.CollectHeartbeat(time.Now().Unix(), conns))
			return sendMsg(hb)
		}
		_ = sendHB()

		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-sessionCtx.Done():
				return
			case <-ticker.C:
				if err := sendHB(); err != nil {
					cancelSession()
					return
				}
			}
		}
	}()

	// Flow & live speed report loop (5s)
	go func() {
		const intervalSec = 5.0
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		lastPoll := time.Now()
		for {
			select {
			case <-sessionCtx.Done():
				return
			case <-ticker.C:
				now := time.Now()
				elapsed := now.Sub(lastPoll).Seconds()
				if elapsed < 0.5 {
					elapsed = intervalSec
				}
				lastPoll = now

				stats, err := c.mgr.CollectStats()
				if err != nil {
					continue
				}

				totalConns := 0
				deltas := make([]protocol.FlowDelta, 0, len(stats))
				nextActive := make(map[int64]bool)

				for id, d := range stats {
					totalConns += d.ActiveConns
					if d.InBytes > 0 || d.OutBytes > 0 || d.ActiveConns > 0 {
						nextActive[id] = true
						deltas = append(deltas, protocol.FlowDelta{
							RuleID:      id,
							InBytes:     d.InBytes,
							OutBytes:    d.OutBytes,
							InBps:       uint64(float64(d.InBytes) / elapsed),
							OutBps:      uint64(float64(d.OutBytes) / elapsed),
							ActiveConns: d.ActiveConns,
						})
					}
				}
				// Emit zero-speed clearing delta for rules that just went idle
				for prevID := range lastActiveRules {
					if !nextActive[prevID] {
						deltas = append(deltas, protocol.FlowDelta{
							RuleID: prevID,
						})
					}
				}
				lastActiveRules = nextActive

				activeConnsMu.Lock()
				lastActiveConns = totalConns
				activeConnsMu.Unlock()

				if len(deltas) == 0 {
					continue
				}
				msg, err := protocol.NewMessage("", protocol.TypeFlowReport, protocol.FlowReportPayload{
					Timestamp: now.Unix(),
					Deltas:    deltas,
				})
				if err == nil {
					if err := sendMsg(msg); err != nil {
						cancelSession()
						return
					}
				}
			}
		}
	}()

	// Read loop
	for {
		var msg protocol.Message
		if err := conn.ReadJSON(&msg); err != nil {
			return err
		}
		switch msg.Type {
		case protocol.TypeHeartbeatAck:
			continue
		case protocol.TypeSyncRules:
			var p protocol.SyncRulesPayload
			if err := msg.DecodePayload(&p); err != nil {
				c.sendAck(sendMsg, msg.ID, false, err.Error(), "")
				continue
			}
			if err := c.mgr.Sync(p.Rules); err != nil {
				log.Printf("[agent] sync_rules failed: %v", err)
				c.sendAck(sendMsg, msg.ID, false, err.Error(), "")
			} else {
				log.Printf("[agent] synced %d active rule(s)", len(p.Rules))
				c.sendAck(sendMsg, msg.ID, true, "synced", "")
			}
		case protocol.TypeApplyRule:
			var rule protocol.ForwardRule
			if err := msg.DecodePayload(&rule); err != nil {
				c.sendAck(sendMsg, msg.ID, false, err.Error(), "")
				continue
			}
			usedEng, err := c.mgr.Apply(rule)
			if err != nil {
				log.Printf("[agent] apply rule #%d failed: %v", rule.ID, err)
				c.sendAck(sendMsg, msg.ID, false, err.Error(), "")
			} else {
				log.Printf("[agent] applied rule #%d (%s) via engine=%s port=%d -> %s", rule.ID, rule.Name, usedEng, rule.InPort, rule.TargetAddr)
				c.sendAck(sendMsg, msg.ID, true, "applied", usedEng)
			}
		case protocol.TypeDeleteRule:
			var p protocol.DeleteRulePayload
			if err := msg.DecodePayload(&p); err != nil {
				c.sendAck(sendMsg, msg.ID, false, err.Error(), "")
				continue
			}
			if err := c.mgr.Delete(p.RuleID); err != nil {
				c.sendAck(sendMsg, msg.ID, false, err.Error(), "")
			} else {
				log.Printf("[agent] deleted rule #%d", p.RuleID)
				c.sendAck(sendMsg, msg.ID, true, "deleted", "")
			}
		case protocol.TypeDiagnose:
			var req protocol.DiagnoseRequest
			if err := msg.DecodePayload(&req); err != nil {
				resp, _ := protocol.NewMessage(msg.ID, protocol.TypeDiagnoseResult, nil)
				resp.Error = err.Error()
				_ = sendMsg(resp)
				continue
			}
			var res protocol.DiagnoseResult
			if req.Mode == "tunnel" {
				res = c.runTunnelProbe(req)
			} else {
				res = runDiagnose(req)
			}
			resp, _ := protocol.NewMessage(msg.ID, protocol.TypeDiagnoseResult, res)
			_ = sendMsg(resp)
		case protocol.TypeTraceroute:
			var req protocol.TracerouteRequest
			if err := msg.DecodePayload(&req); err != nil {
				resp, _ := protocol.NewMessage(msg.ID, protocol.TypeTracerouteResult, nil)
				resp.Error = err.Error()
				_ = sendMsg(resp)
				continue
			}
			msgID := msg.ID
			go func() {
				res := runTraceroute(req)
				resp, _ := protocol.NewMessage(msgID, protocol.TypeTracerouteResult, res)
				_ = sendMsg(resp)
			}()
		}
	}
}

func (c *Client) sendAck(sendFn func(protocol.Message) error, id string, ok bool, message, eng string) {
	ack, _ := protocol.NewMessage(id, protocol.TypeAck, protocol.AckPayload{
		OK:      ok,
		Message: message,
		Engine:  eng,
	})
	if !ok {
		ack.Error = message
	}
	_ = sendFn(ack)
}

func runDiagnose(req protocol.DiagnoseRequest) protocol.DiagnoseResult {
	timeout := time.Duration(req.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	parts := strings.Split(req.TargetAddr, ",")
	results := make([]protocol.DiagnoseTargetResult, 0, len(parts))
	for _, raw := range parts {
		target := strings.TrimSpace(raw)
		if target == "" {
			continue
		}
		start := time.Now()
		conn, err := net.DialTimeout("tcp", target, timeout)
		elapsed := float64(time.Since(start).Microseconds()) / 1000.0
		if err != nil {
			results = append(results, protocol.DiagnoseTargetResult{
				Target:    target,
				Reachable: false,
				LatencyMs: elapsed,
				Error:     err.Error(),
			})
		} else {
			_ = conn.Close()
			results = append(results, protocol.DiagnoseTargetResult{
				Target:    target,
				Reachable: true,
				LatencyMs: elapsed,
			})
		}
	}
	return protocol.DiagnoseResult{
		Results:   results,
		CheckedAt: time.Now(),
	}
}

func normalizeWSURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("panel URL is required")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid panel URL %q: %w", raw, err)
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/ws/agent"
	}
	return u.String(), nil
}

// runTunnelProbe measures the RTT through a FEC tunnel rule running on this (entry) node.
func (c *Client) runTunnelProbe(req protocol.DiagnoseRequest) protocol.DiagnoseResult {
	timeout := time.Duration(req.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	r := protocol.DiagnoseTargetResult{Target: req.TargetAddr, Note: "隧道内 RTT (KCP+FEC)"}
	ms, err := c.mgr.ProbeTunnel(req.RuleID, timeout)
	if err != nil {
		r.Error = err.Error()
	} else {
		r.Reachable = true
		r.LatencyMs = ms
	}
	return protocol.DiagnoseResult{Results: []protocol.DiagnoseTargetResult{r}, CheckedAt: time.Now()}
}
