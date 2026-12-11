//go:build !linux

package engine

// TCShaper is a no-op stub on non-Linux operating systems.
type TCShaper struct{}

// NewTCShaper creates a stub TCShaper.
func NewTCShaper() *TCShaper {
	return &TCShaper{}
}

// Available always reports false on non-Linux hosts.
func (s *TCShaper) Available() (bool, string) {
	return false, "tc rate limiting is only supported on Linux"
}

// ApplySpeedLimit is a no-op on non-Linux hosts.
func (s *TCShaper) ApplySpeedLimit(ruleID int64, iface string, mbps int) {}

// DeleteSpeedLimit is a no-op on non-Linux hosts.
func (s *TCShaper) DeleteSpeedLimit(ruleID int64) {}

// CleanupAll is a no-op on non-Linux hosts.
func (s *TCShaper) CleanupAll() {}
