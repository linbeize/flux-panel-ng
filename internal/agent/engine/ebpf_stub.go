package engine

import (
	"errors"
	"fmt"
	"os"
	"runtime"

	"flux-panel-ng/internal/protocol"
)

// ErrEBPFNotImplemented is returned when attempting to apply rules to the reserved eBPF engine.
var ErrEBPFNotImplemented = errors.New("ebpf engine is reserved for future TC-BPF/XDP implementation; use nftables or userspace")

// EBPFMapKey models the planned BPF hash map key for L4 rule lookup in TC-BPF / XDP programs.
// Kept as an explicit schema stub for future cilium/ebpf integration.
type EBPFMapKey struct {
	Protocol uint8  // IPPROTO_TCP (6) or IPPROTO_UDP (17)
	Pad      uint8
	DstPort  uint16 // network byte order
}

// EBPFMapValue models the planned BPF hash map value for DNAT target & stats indexing.
type EBPFMapValue struct {
	RuleID         uint64
	TargetIPv4     uint32 // network byte order
	TargetPort     uint16 // network byte order
	SpeedLimitMbps uint16
}

// EBPFStatsValue models the planned per-CPU BPF stats map counters.
type EBPFStatsValue struct {
	InBytes  uint64
	OutBytes uint64
}

// EBPFEngine is a placeholder ForwardEngine that probes Linux BTF support and
// reserves the interface contract for future TC-BPF / XDP kernel forwarding.
type EBPFEngine struct{}

// NewEBPFEngine constructs the reserved eBPF engine stub.
func NewEBPFEngine() *EBPFEngine {
	return &EBPFEngine{}
}

// Name returns "ebpf".
func (e *EBPFEngine) Name() string {
	return protocol.EngineEBPF
}

// Available checks whether Linux BTF (/sys/kernel/btf/vmlinux) exists, while
// reporting that packet forwarding is not yet implemented.
func (e *EBPFEngine) Available() (bool, string) {
	if runtime.GOOS != "linux" {
		return false, fmt.Sprintf("eBPF requires Linux (current OS: %s)", runtime.GOOS)
	}
	if _, err := os.Stat("/sys/kernel/btf/vmlinux"); err != nil {
		return false, "kernel BTF (/sys/kernel/btf/vmlinux) not available"
	}
	return false, "BTF detected, TC-BPF/XDP forwarding reserved for future release"
}

// BTFReady reports whether /sys/kernel/btf/vmlinux is present on Linux.
func (e *EBPFEngine) BTFReady() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	_, err := os.Stat("/sys/kernel/btf/vmlinux")
	return err == nil
}

// Apply returns ErrEBPFNotImplemented.
func (e *EBPFEngine) Apply(rule protocol.ForwardRule) error {
	return ErrEBPFNotImplemented
}

// Delete is a no-op for the stub engine.
func (e *EBPFEngine) Delete(ruleID int64) error {
	return nil
}

// Sync returns ErrEBPFNotImplemented if any rules target eBPF.
func (e *EBPFEngine) Sync(rules []protocol.ForwardRule) error {
	if len(rules) == 0 {
		return nil
	}
	return ErrEBPFNotImplemented
}

// CollectStats returns an empty map.
func (e *EBPFEngine) CollectStats() (map[int64]TrafficDelta, error) {
	return map[int64]TrafficDelta{}, nil
}

// Close is a no-op.
func (e *EBPFEngine) Close() error {
	return nil
}
