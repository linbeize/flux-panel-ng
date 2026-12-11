package protocol

import (
	"encoding/json"
	"fmt"
	"time"
)

// Message types exchanged between flux-panel and flux-agent over WebSocket.
const (
	TypeAuth           = "auth"
	TypeAuthOK         = "auth_ok"
	TypeHeartbeat      = "heartbeat"
	TypeHeartbeatAck   = "heartbeat_ack"
	TypeSyncRules      = "sync_rules"
	TypeApplyRule      = "apply_rule"
	TypeDeleteRule     = "delete_rule"
	TypeAck            = "ack"
	TypeFlowReport     = "flow_report"
	TypeDiagnose         = "diagnose"
	TypeDiagnoseResult   = "diagnose_result"
	TypeTraceroute       = "traceroute"
	TypeTracerouteResult = "traceroute_result"
)

// Engine identifiers.
const (
	EngineAuto      = "auto"
	EngineNftables  = "nftables"
	EngineUserspace = "userspace"
	EngineEBPF      = "ebpf"
)

// Tunnel types.
const (
	TunnelTypePortForward = 1 // Direct L4 port forwarding
	TunnelTypeTLSTunnel   = 2 // Encrypted TLS relay tunnel (entry -> exit)
)

// Rule roles.
const (
	RoleDirect = "direct"
	RoleEntry  = "entry"
	RoleExit   = "exit"
)

// Message is the JSON WebSocket envelope shared by panel and agent.
type Message struct {
	ID      string          `json:"id,omitempty"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Error   string          `json:"error,omitempty"`
}

// NewMessage constructs a Message with a JSON-encoded payload.
func NewMessage(id, msgType string, payload any) (Message, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return Message{}, fmt.Errorf("marshal %s payload: %w", msgType, err)
		}
		raw = b
	}
	return Message{
		ID:      id,
		Type:    msgType,
		Payload: raw,
	}, nil
}

// DecodePayload unmarshals a Message's payload into dst.
func (m Message) DecodePayload(dst any) error {
	if len(m.Payload) == 0 {
		return nil
	}
	return json.Unmarshal(m.Payload, dst)
}

// SystemInfo carries node host metadata and forwarding engine capabilities.
type SystemInfo struct {
	Version          string   `json:"version"`
	OS               string   `json:"os"`
	Arch             string   `json:"arch"`
	Kernel           string   `json:"kernel"`
	CPUCores         int      `json:"cpu_cores"`
	MemTotalBytes    uint64   `json:"mem_total_bytes"`
	MemUsedBytes     uint64   `json:"mem_used_bytes"`
	UptimeSeconds    uint64   `json:"uptime_seconds"`
	SupportedEngines []string `json:"supported_engines"`
	NftablesReady    bool     `json:"nftables_ready"`
	NftablesReason   string   `json:"nftables_reason,omitempty"`
	TCReady          bool     `json:"tc_ready"`
	TCReason         string   `json:"tc_reason,omitempty"`
	EBPFBTFReady     bool     `json:"ebpf_btf_ready"`
	EBPFReason       string   `json:"ebpf_reason,omitempty"`
}

// AuthPayload is sent by flux-agent immediately after connecting.
type AuthPayload struct {
	Secret string     `json:"secret"`
	System SystemInfo `json:"system"`
}

// AuthOKPayload is returned by flux-panel upon successful authentication.
type AuthOKPayload struct {
	NodeID   int64  `json:"node_id"`
	NodeName string `json:"node_name"`
}

// HeartbeatPayload carries periodic live host metrics.
type HeartbeatPayload struct {
	Timestamp      int64   `json:"timestamp"`
	CPUPercent     float64 `json:"cpu_percent"`
	MemUsedBytes   uint64  `json:"mem_used_bytes"`
	MemTotalBytes  uint64  `json:"mem_total_bytes"`
	DiskUsedBytes  uint64  `json:"disk_used_bytes"`
	DiskTotalBytes uint64  `json:"disk_total_bytes"`
	Load1          float64 `json:"load1"`
	ActiveConns    int     `json:"active_conns"`
	NetRxBps       uint64  `json:"net_rx_bps"`
	NetTxBps       uint64  `json:"net_tx_bps"`
	UptimeSeconds  uint64  `json:"uptime_seconds"`
}

// ForwardRule describes a single forwarding rule executed on a node.
type ForwardRule struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	Engine         string `json:"engine"`           // "auto", "nftables", "userspace", "ebpf"
	Protocol       string `json:"protocol"`         // "tcp", "udp", "both"
	TunnelType     int    `json:"tunnel_type"`      // 1 = port forward, 2 = encrypted TLS tunnel
	Role           string `json:"role"`             // "direct", "entry", "exit"
	ListenAddr     string `json:"listen_addr"`      // e.g. "0.0.0.0" or "[::]"
	InPort         int    `json:"in_port"`          // local listening port
	TargetAddr     string `json:"target_addr"`      // comma-separated host:port list
	OutInterface   string `json:"out_interface"`    // optional egress interface name
	SpeedLimitMbps int    `json:"speed_limit_mbps"` // 0 = unlimited
	TLSServerName  string `json:"tls_server_name,omitempty"`
	TLSSecret      string `json:"tls_secret,omitempty"`
	FECEnabled     bool   `json:"fec_enabled,omitempty"`
	FECDataShards  int    `json:"fec_data_shards,omitempty"`
	FECParityShards int   `json:"fec_parity_shards,omitempty"`
	FECEncrypt     bool   `json:"fec_encrypt,omitempty"`
	// Mux selects the multiplexed FEC tunnel (smux over a shared KCP session). On the entry
	// rule TargetAddr is the tunnel exit and MuxTarget the real destination; the exit rule is
	// one per tunnel, has no fixed target and serves whatever the entry streams ask for.
	Mux       bool   `json:"mux,omitempty"`
	MuxTarget string `json:"mux_target,omitempty"`
}

// SyncRulesPayload pushes the full active ruleset to an agent.
type SyncRulesPayload struct {
	Rules []ForwardRule `json:"rules"`
}

// DeleteRulePayload deletes a rule by ID on an agent.
type DeleteRulePayload struct {
	RuleID int64 `json:"rule_id"`
}

// AckPayload acknowledges a sync/apply/delete operation.
type AckPayload struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
	Engine  string `json:"engine,omitempty"`
}

// FlowDelta represents incremental traffic counters and live speeds for one rule.
type FlowDelta struct {
	RuleID      int64  `json:"rule_id"`
	InBytes     uint64 `json:"in_bytes"`
	OutBytes    uint64 `json:"out_bytes"`
	InBps       uint64 `json:"in_bps"`
	OutBps      uint64 `json:"out_bps"`
	ActiveConns int    `json:"active_conns"`
}

// FlowReportPayload sends rule traffic deltas from agent to panel.
type FlowReportPayload struct {
	Timestamp int64       `json:"timestamp"`
	Deltas    []FlowDelta `json:"deltas"`
}

// DiagnoseRequest triggers a TCP connectivity & latency check from an agent.
type DiagnoseRequest struct {
	TargetAddr string `json:"target_addr"`
	TimeoutMs  int    `json:"timeout_ms,omitempty"`
	// Mode "tunnel" asks the entry agent to measure the RTT through the rule's own
	// KCP+FEC tunnel (RuleID) instead of opening a plain TCP connection.
	Mode   string `json:"mode,omitempty"`
	RuleID int64  `json:"rule_id,omitempty"`
}

// DiagnoseTargetResult is the probe outcome for one target endpoint.
type DiagnoseTargetResult struct {
	Target    string  `json:"target"`
	Reachable bool    `json:"reachable"`
	LatencyMs float64 `json:"latency_ms"`
	Error     string  `json:"error,omitempty"`
	// Set by the panel: which hop of the path was measured and a human label.
	Segment string `json:"segment,omitempty"` // entry_exit, exit_target, entry_target
	Label   string `json:"label,omitempty"`
	Note    string `json:"note,omitempty"`
}

// DiagnoseResult returns latency measurements for all probed targets.
type DiagnoseResult struct {
	Results   []DiagnoseTargetResult `json:"results"`
	CheckedAt time.Time              `json:"checked_at"`
}

// TracerouteRequest triggers a nexttrace-style hop-by-hop route trace from an agent.
type TracerouteRequest struct {
	Target   string `json:"target"`
	Protocol string `json:"protocol,omitempty"` // "icmp", "tcp", "udp"
	Port     int    `json:"port,omitempty"`     // target port for tcp/udp (default 443)
	MaxHops  int    `json:"max_hops,omitempty"`
}

// TraceHop describes one hop along a traceroute path.
type TraceHop struct {
	TTL       int     `json:"ttl"`
	IP        string  `json:"ip,omitempty"`
	Host      string  `json:"host,omitempty"`
	ASN       string  `json:"asn,omitempty"`
	Org       string  `json:"org,omitempty"`
	Location  string  `json:"location,omitempty"`
	LatencyMs float64 `json:"latency_ms,omitempty"`
	LossPct   float64 `json:"loss_pct,omitempty"`
	Timeout   bool    `json:"timeout,omitempty"`
}

// TracerouteResult returns hop-by-hop route tracing output from an agent.
type TracerouteResult struct {
	Target     string     `json:"target"`
	ResolvedIP string     `json:"resolved_ip,omitempty"`
	Protocol   string     `json:"protocol"`
	Port       int        `json:"port,omitempty"`
	Method     string     `json:"method"` // "nexttrace", "traceroute", or "tracepath"
	Hops       []TraceHop `json:"hops"`
	RawOutput  string     `json:"raw_output,omitempty"`
	DurationMs int64      `json:"duration_ms"`
	Error      string     `json:"error,omitempty"`
}
