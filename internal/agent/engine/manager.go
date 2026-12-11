package engine

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"flux-panel-ng/internal/protocol"
)

// Manager coordinates multiple ForwardEngine implementations (nftables, userspace, ebpf)
// and tracks which engine owns each active rule ID.
type Manager struct {
	mu      sync.Mutex
	engines map[string]ForwardEngine
	ruleOwn map[int64]string // ruleID -> engine name
	tc      *TCShaper
}

// NewManager initializes all built-in forwarding engines.
func NewManager(nft ForwardEngine, usr ForwardEngine, ebpf ForwardEngine, tc *TCShaper) *Manager {
	if usr == nil {
		usr = NewUserspaceEngine()
	}
	if ebpf == nil {
		ebpf = NewEBPFEngine()
	}
	if tc == nil {
		tc = NewTCShaper()
	}
	engines := map[string]ForwardEngine{
		protocol.EngineUserspace: usr,
		protocol.EngineEBPF:      ebpf,
	}
	if nft != nil {
		engines[protocol.EngineNftables] = nft
	}
	return &Manager{
		engines: engines,
		ruleOwn: make(map[int64]string),
		tc:      tc,
	}
}

// Capabilities returns availability details for each engine and subsystem.
type Capabilities struct {
	SupportedEngines []string
	NftablesReady    bool
	NftablesReason   string
	TCReady          bool
	TCReason         string
	EBPFBTFReady     bool
	EBPFReason       string
}

// ProbeCapabilities inspects host readiness across all engines.
func (m *Manager) ProbeCapabilities() Capabilities {
	var caps Capabilities
	if nft, ok := m.engines[protocol.EngineNftables]; ok {
		ready, reason := nft.Available()
		caps.NftablesReady = ready
		caps.NftablesReason = reason
		if ready {
			caps.SupportedEngines = append(caps.SupportedEngines, protocol.EngineNftables)
		}
	}
	if usr, ok := m.engines[protocol.EngineUserspace]; ok {
		if ready, _ := usr.Available(); ready {
			caps.SupportedEngines = append(caps.SupportedEngines, protocol.EngineUserspace)
		}
	}
	tcReady, tcReason := m.tc.Available()
	caps.TCReady = tcReady
	caps.TCReason = tcReason

	if ebpf, ok := m.engines[protocol.EngineEBPF]; ok {
		if stub, isStub := ebpf.(*EBPFEngine); isStub {
			caps.EBPFBTFReady = stub.BTFReady()
		}
		ready, reason := ebpf.Available()
		caps.EBPFReason = reason
		if ready {
			caps.SupportedEngines = append(caps.SupportedEngines, protocol.EngineEBPF)
		}
	}
	return caps
}

// ResolveEngine selects the concrete engine name for a rule.
func (m *Manager) ResolveEngine(rule protocol.ForwardRule) (string, error) {
	req := strings.ToLower(strings.TrimSpace(rule.Engine))
	if req == "" || req == protocol.EngineAuto {
		// Encrypted TLS tunnels always require userspace framing.
		if rule.TunnelType == protocol.TunnelTypeTLSTunnel {
			return protocol.EngineUserspace, nil
		}
		if nft, ok := m.engines[protocol.EngineNftables]; ok {
			if ready, _ := nft.Available(); ready {
				return protocol.EngineNftables, nil
			}
		}
		return protocol.EngineUserspace, nil
	}

	eng, ok := m.engines[req]
	if !ok {
		return "", fmt.Errorf("unknown forwarding engine %q", rule.Engine)
	}
	ready, reason := eng.Available()
	if !ready {
		return "", fmt.Errorf("engine %q unavailable: %s", req, reason)
	}
	if req == protocol.EngineNftables && rule.TunnelType == protocol.TunnelTypeTLSTunnel {
		return "", fmt.Errorf("engine %q does not support encrypted TLS tunnel mode", req)
	}
	return req, nil
}

// Apply routes a rule to its resolved engine, removing it from any previous engine if changed.
func (m *Manager) Apply(rule protocol.ForwardRule) (string, error) {
	engName, err := m.ResolveEngine(rule)
	if err != nil {
		return "", err
	}

	m.mu.Lock()
	prevEngName, hadPrev := m.ruleOwn[rule.ID]
	m.mu.Unlock()

	if hadPrev && prevEngName != engName {
		if oldEng, ok := m.engines[prevEngName]; ok {
			_ = oldEng.Delete(rule.ID)
		}
	}

	if err := m.engines[engName].Apply(rule); err != nil {
		return "", err
	}

	m.mu.Lock()
	m.ruleOwn[rule.ID] = engName
	m.mu.Unlock()
	return engName, nil
}

// Delete removes a rule from whichever engine currently owns it.
func (m *Manager) Delete(ruleID int64) error {
	m.mu.Lock()
	engName, ok := m.ruleOwn[ruleID]
	if ok {
		delete(m.ruleOwn, ruleID)
	}
	m.mu.Unlock()

	if ok {
		if eng, exists := m.engines[engName]; exists {
			return eng.Delete(ruleID)
		}
		return nil
	}
	// Fallback: try deleting across all engines idempotently.
	for _, eng := range m.engines {
		_ = eng.Delete(ruleID)
	}
	return nil
}

// Sync partitions the desired rule set by resolved engine and syncs each engine.
func (m *Manager) Sync(rules []protocol.ForwardRule) error {
	grouped := make(map[string][]protocol.ForwardRule)
	nextOwners := make(map[int64]string, len(rules))

	for _, r := range rules {
		engName, err := m.ResolveEngine(r)
		if err != nil {
			return fmt.Errorf("rule %d (%s): %w", r.ID, r.Name, err)
		}
		grouped[engName] = append(grouped[engName], r)
		nextOwners[r.ID] = engName
	}

	var firstErr error
	for name, eng := range m.engines {
		if err := eng.Sync(grouped[name]); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	m.mu.Lock()
	m.ruleOwn = nextOwners
	m.mu.Unlock()
	return firstErr
}

// CollectStats aggregates traffic deltas from all engines.
func (m *Manager) CollectStats() (map[int64]TrafficDelta, error) {
	merged := make(map[int64]TrafficDelta)
	for _, eng := range m.engines {
		part, err := eng.CollectStats()
		if err != nil {
			continue
		}
		for id, d := range part {
			prev := merged[id]
			prev.InBytes += d.InBytes
			prev.OutBytes += d.OutBytes
			prev.ActiveConns += d.ActiveConns
			merged[id] = prev
		}
	}
	return merged, nil
}

// Close tears down all registered engines.
func (m *Manager) Close() error {
	var firstErr error
	for _, eng := range m.engines {
		if err := eng.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ProbeTunnel measures FEC tunnel RTT for an entry rule owned by the userspace engine.
func (m *Manager) ProbeTunnel(ruleID int64, timeout time.Duration) (float64, error) {
	m.mu.Lock()
	eng := m.engines[protocol.EngineUserspace]
	m.mu.Unlock()
	usr, ok := eng.(*UserspaceEngine)
	if !ok {
		return 0, errors.New("userspace engine unavailable")
	}
	return usr.ProbeTunnel(ruleID, timeout)
}
