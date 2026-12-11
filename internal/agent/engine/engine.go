package engine

import "flux-panel-ng/internal/protocol"

// TrafficDelta holds incremental byte counters collected since the previous poll.
type TrafficDelta struct {
	InBytes     uint64
	OutBytes    uint64
	ActiveConns int
}

// ForwardEngine defines the pluggable forwarding backend contract implemented by
// nftables, userspace, and the reserved eBPF engine.
type ForwardEngine interface {
	// Name returns the canonical engine identifier ("nftables", "userspace", "ebpf").
	Name() string

	// Available reports whether this engine can execute forwarding rules on the host,
	// along with a human-readable diagnostic reason.
	Available() (bool, string)

	// Apply creates or updates a single forwarding rule.
	Apply(rule protocol.ForwardRule) error

	// Delete removes a forwarding rule by ID. Missing rules should not error.
	Delete(ruleID int64) error

	// Sync reconciles the active rule set with the supplied list.
	Sync(rules []protocol.ForwardRule) error

	// CollectStats returns incremental per-rule byte deltas since the last call.
	CollectStats() (map[int64]TrafficDelta, error)

	// Close tears down all rules and releases engine resources.
	Close() error
}
