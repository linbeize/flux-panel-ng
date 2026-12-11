//go:build !linux

package engine

import (
	"fmt"
	"runtime"

	"flux-panel-ng/internal/protocol"
)

// NftablesEngine is a stub on non-Linux platforms where netlink nftables is unavailable.
type NftablesEngine struct{}

// NewNftablesEngine constructs the non-Linux nftables stub.
func NewNftablesEngine(_ *TCShaper) *NftablesEngine {
	return &NftablesEngine{}
}

// Name returns "nftables".
func (e *NftablesEngine) Name() string {
	return protocol.EngineNftables
}

// Available reports false on non-Linux hosts.
func (e *NftablesEngine) Available() (bool, string) {
	return false, fmt.Sprintf("nftables kernel forwarding requires Linux (current OS: %s)", runtime.GOOS)
}

// Apply returns an unsupported-OS error on non-Linux hosts.
func (e *NftablesEngine) Apply(rule protocol.ForwardRule) error {
	return fmt.Errorf("nftables engine not supported on %s", runtime.GOOS)
}

// Delete is a no-op on non-Linux hosts.
func (e *NftablesEngine) Delete(ruleID int64) error {
	return nil
}

// Sync returns an error if non-empty rules target nftables on non-Linux hosts.
func (e *NftablesEngine) Sync(rules []protocol.ForwardRule) error {
	if len(rules) == 0 {
		return nil
	}
	return fmt.Errorf("nftables engine not supported on %s", runtime.GOOS)
}

// CollectStats returns an empty map on non-Linux hosts.
func (e *NftablesEngine) CollectStats() (map[int64]TrafficDelta, error) {
	return map[int64]TrafficDelta{}, nil
}

// Close is a no-op on non-Linux hosts.
func (e *NftablesEngine) Close() error {
	return nil
}
