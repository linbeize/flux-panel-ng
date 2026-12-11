package db

import "time"

// Role constants matching flux-panel conventions.
const (
	RoleAdmin = 0
	RoleUser  = 1
)

// Status constants.
const (
	StatusDisabled = 0
	StatusActive   = 1
)

// Flow billing modes.
const (
	FlowModeSingle = 1 // Unidirectional billing (in_bytes + out_bytes or max, here max/upload/download counted once; we bill total/2 or upload+download? Wait: in flux-panel flow=1 means unidirectional (upload OR download counted once, i.e. out_flow or in_flow), flow=2 means bidirectional (in_flow + out_flow))
	FlowModeDouble = 2 // Bidirectional billing (in_bytes + out_bytes)
)

// User represents a panel administrator or tenant user.
type User struct {
	ID             int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	Username       string    `gorm:"size:100;uniqueIndex;not null" json:"username"`
	PasswordHash   string    `gorm:"size:200;not null" json:"-"`
	Role           int       `gorm:"not null" json:"role"` // 0=admin, 1=user
	ExpTime        int64     `gorm:"not null;default:0" json:"exp_time"` // unix ms; 0 = never expires
	FlowLimitBytes int64     `gorm:"not null;default:0" json:"flow_limit_bytes"` // 0 = unlimited
	InFlow         int64     `gorm:"not null;default:0" json:"in_flow"`
	OutFlow        int64     `gorm:"not null;default:0" json:"out_flow"`
	FlowResetDay   int       `gorm:"not null;default:1" json:"flow_reset_day"` // 1..28, 0 = disabled
	LastResetMonth string    `gorm:"size:16;not null;default:''" json:"last_reset_month"`
	MaxForwards    int       `gorm:"not null;default:20" json:"max_forwards"`
	Status         int       `gorm:"not null;default:1" json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Node represents a remote or local forwarding server running flux-agent.
type Node struct {
	ID            int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	Name          string     `gorm:"size:100;not null" json:"name"`
	Secret        string     `gorm:"size:100;uniqueIndex;not null" json:"secret"`
	IP            string     `gorm:"size:255;not null;default:''" json:"ip"`
	ServerIP      string     `gorm:"size:128;not null" json:"server_ip"`
	PortStart     int        `gorm:"not null;default:10000" json:"port_start"`
	PortEnd       int        `gorm:"not null;default:65000" json:"port_end"`
	Status        int        `gorm:"not null;default:0" json:"status"` // 1=online, 0=offline
	Version       string     `gorm:"size:64;not null;default:''" json:"version"`
	OS            string     `gorm:"size:32;not null;default:''" json:"os"`
	Arch          string     `gorm:"size:32;not null;default:''" json:"arch"`
	Kernel        string     `gorm:"size:128;not null;default:''" json:"kernel"`
	EnginesJSON   string     `gorm:"type:text;not null;default:'[]'" json:"engines_json"`
	NftablesReady bool       `gorm:"not null;default:false" json:"nftables_ready"`
	TCReady       bool       `gorm:"not null;default:false" json:"tc_ready"`
	EBPFReady     bool       `gorm:"not null;default:false" json:"ebpf_ready"`
	MemTotalBytes uint64     `gorm:"not null;default:0" json:"mem_total_bytes"`
	MemUsedBytes  uint64     `gorm:"not null;default:0" json:"mem_used_bytes"`
	UptimeSeconds uint64     `gorm:"not null;default:0" json:"uptime_seconds"`
	LastSeenAt    *time.Time `json:"last_seen_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// Tunnel defines how traffic flows from an entry node (and optional exit node).
type Tunnel struct {
	ID            int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	Name          string    `gorm:"size:100;not null" json:"name"`
	Engine        string    `gorm:"size:32;not null;default:'auto'" json:"engine"`   // auto, nftables, userspace, ebpf
	Type          int       `gorm:"not null;default:1" json:"type"`                 // 1=port forward, 2=TLS tunnel
	Protocol      string    `gorm:"size:16;not null;default:'both'" json:"protocol"` // tcp, udp, both
	FlowMode      int       `gorm:"not null;default:2" json:"flow_mode"`            // 1=single, 2=double
	TrafficRatio  float64   `gorm:"not null;default:1.0" json:"traffic_ratio"`
	InNodeID      int64     `gorm:"not null" json:"in_node_id"`
	OutNodeID     int64     `gorm:"not null;default:0" json:"out_node_id"`
	ListenAddr      string    `gorm:"size:64;not null;default:'0.0.0.0'" json:"listen_addr"`
	InterfaceName   string    `gorm:"size:64;not null;default:''" json:"interface_name"`
	FECEnabled      bool      `gorm:"not null;default:false" json:"fec_enabled"`
	FECDataShards   int       `gorm:"not null;default:10" json:"fec_data_shards"`
	FECParityShards int       `gorm:"not null;default:3" json:"fec_parity_shards"`
	FECEncrypt      bool      `gorm:"not null;default:false" json:"fec_encrypt"`
	Mux             bool      `gorm:"not null;default:false" json:"mux"`      // FEC tunnel: one shared exit port, streams multiplexed over KCP
	OutPort         int       `gorm:"not null;default:0" json:"out_port"`    // the shared exit port when Mux
	Status          int       `gorm:"not null;default:1" json:"status"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// UserTunnel grants a non-admin user quota and access to a specific tunnel.
type UserTunnel struct {
	ID             int64  `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID         int64  `gorm:"not null;index" json:"user_id"`
	TunnelID       int64  `gorm:"not null;index" json:"tunnel_id"`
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

// Forward represents an active or paused forwarding rule owned by a user.
type Forward struct {
	ID         int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID     int64     `gorm:"not null;index" json:"user_id"`
	Name       string    `gorm:"size:100;not null" json:"name"`
	TunnelID   int64     `gorm:"not null;index" json:"tunnel_id"`
	InPort     int       `gorm:"not null" json:"in_port"`
	OutPort    int       `gorm:"not null;default:0" json:"out_port"`
	RemoteAddr string    `gorm:"type:text;not null" json:"remote_addr"`
	Engine     string    `gorm:"size:32;not null;default:''" json:"engine"` // "" = follow tunnel; auto, nftables, userspace, ebpf
	Status     int       `gorm:"not null;default:1" json:"status"` // 1=active, 0=paused
	InFlow     int64     `gorm:"not null;default:0" json:"in_flow"`
	OutFlow    int64     `gorm:"not null;default:0" json:"out_flow"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// SpeedLimit defines a reusable bandwidth limit profile in Mbps.
type SpeedLimit struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	Name      string    `gorm:"size:100;not null" json:"name"`
	SpeedMbps int       `gorm:"not null" json:"speed_mbps"`
	TunnelID  int64     `gorm:"not null;default:0" json:"tunnel_id"`
	Status    int       `gorm:"not null;default:1" json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// FlowStat aggregates hourly traffic per user for dashboard charts.
type FlowStat struct {
	ID         int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID     int64     `gorm:"not null;index:idx_user_hour,unique" json:"user_id"`
	HourBucket string    `gorm:"size:32;not null;index:idx_user_hour,unique" json:"hour_bucket"` // e.g. "2026-12-10 16:00"
	InBytes    int64     `gorm:"not null;default:0" json:"in_bytes"`
	OutBytes   int64     `gorm:"not null;default:0" json:"out_bytes"`
	CreatedAt  time.Time `json:"created_at"`
}

// ForwardFlowStat aggregates daily traffic per forward rule for monthly charts and top route rankings.
type ForwardFlowStat struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID    int64     `gorm:"not null;index" json:"user_id"`
	ForwardID int64     `gorm:"not null;index:idx_fwd_day,unique" json:"forward_id"`
	DayBucket string    `gorm:"size:16;not null;index:idx_fwd_day,unique" json:"day_bucket"` // e.g. "2026-12-11"
	InBytes   int64     `gorm:"not null;default:0" json:"in_bytes"`
	OutBytes  int64     `gorm:"not null;default:0" json:"out_bytes"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Announcement stores panel-wide notices displayed on the Announcements page.
type Announcement struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	Title     string    `gorm:"size:200;not null" json:"title"`
	Content   string    `gorm:"type:text;not null" json:"content"`
	Pinned    bool      `gorm:"not null;default:false" json:"pinned"`
	Status    int       `gorm:"not null;default:1" json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AuditLog records user operations ("audit") and connection/diagnose events ("conn").
type AuditLog struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID    int64     `gorm:"not null;index" json:"user_id"`
	Username  string    `gorm:"size:100;not null" json:"username"`
	Category  string    `gorm:"size:16;not null;index;default:'audit'" json:"category"` // "audit" | "conn"
	Action    string    `gorm:"size:64;not null;index" json:"action"`
	Target    string    `gorm:"size:128;not null;default:''" json:"target"`
	Detail    string    `gorm:"type:text;not null;default:''" json:"detail"`
	SourceIP  string    `gorm:"size:64;not null;default:''" json:"source_ip"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
}

// RedeemCode grants traffic quota, validity days, or tunnel access when redeemed.
type RedeemCode struct {
	ID          int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	Code        string     `gorm:"size:64;uniqueIndex;not null" json:"code"`
	Name        string     `gorm:"size:100;not null;default:''" json:"name"`
	FlowGB      int64      `gorm:"not null;default:0" json:"flow_gb"`
	Days        int        `gorm:"not null;default:0" json:"days"`
	MaxForwards int        `gorm:"not null;default:0" json:"max_forwards"`
	TunnelID    int64      `gorm:"not null;default:0" json:"tunnel_id"` // legacy: resolved to the tunnel's entry node
	NodeID      int64      `gorm:"not null;default:0" json:"node_id"`
	UsedBy      int64      `gorm:"not null;default:0" json:"used_by"`
	UsedByName  string     `gorm:"size:100;not null;default:''" json:"used_by_name"`
	UsedAt      *time.Time `json:"used_at"`
	CreatedAt   time.Time  `json:"created_at"`
}
