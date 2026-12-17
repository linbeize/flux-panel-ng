//go:build linux

package engine

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"flux-panel-ng/internal/protocol"

	"github.com/google/nftables"
	"github.com/google/nftables/binaryutil"
	"github.com/google/nftables/expr"
	"golang.org/x/sys/unix"
)

const (
	nftTableV4 = "flux_panel_v4"
	nftTableV6 = "flux_panel_v6"
)

// NftablesEngine implements kernel-level L4 port forwarding using Linux nftables
// via pure-Go netlink, paired with TCShaper for optional per-rule egress rate limits.
type NftablesEngine struct {
	mu          sync.Mutex
	rules       map[int64]protocol.ForwardRule
	prevIn      map[int64]uint64
	prevOut     map[int64]uint64
	tc          *TCShaper
	tablePolicy nftables.ChainPolicy
}

// NewNftablesEngine creates a kernel nftables forwarding engine.
func NewNftablesEngine(tc *TCShaper) *NftablesEngine {
	if tc == nil {
		tc = NewTCShaper()
	}
	return &NftablesEngine{
		rules:       make(map[int64]protocol.ForwardRule),
		prevIn:      make(map[int64]uint64),
		prevOut:     make(map[int64]uint64),
		tc:          tc,
		tablePolicy: nftables.ChainPolicyAccept,
	}
}

// Name returns "nftables".
func (e *NftablesEngine) Name() string {
	return protocol.EngineNftables
}

// Available probes whether netlink nftables access works on this Linux host.
func (e *NftablesEngine) Available() (bool, string) {
	conn, err := nftables.New()
	if err != nil {
		return false, fmt.Sprintf("nftables netlink unavailable: %v", err)
	}
	if _, err := conn.ListTables(); err != nil {
		return false, fmt.Sprintf("nftables netlink permission denied or kernel module missing: %v", err)
	}
	return true, "nftables netlink ready"
}

func ensureIPForwarding(needV6 bool) {
	_ = os.WriteFile("/proc/sys/net/ipv4/ip_forward", []byte("1\n"), 0644)
	if needV6 {
		// Preserve SLAAC default route on VPSes where Router Advertisements set IPv6 gateway
		// (Linux drops RA routes when forwarding=1 unless accept_ra=2).
		_ = os.WriteFile("/proc/sys/net/ipv6/conf/all/accept_ra", []byte("2\n"), 0644)
		_ = os.WriteFile("/proc/sys/net/ipv6/conf/default/accept_ra", []byte("2\n"), 0644)
		if matches, err := filepath.Glob("/proc/sys/net/ipv6/conf/*/accept_ra"); err == nil {
			for _, p := range matches {
				if strings.Contains(p, "/lo/") {
					continue
				}
				_ = os.WriteFile(p, []byte("2\n"), 0644)
			}
		}
		_ = os.WriteFile("/proc/sys/net/ipv6/conf/all/forwarding", []byte("1\n"), 0644)
	}
}

// Apply adds or updates a single rule and reconciles nftables state.
func (e *NftablesEngine) Apply(rule protocol.ForwardRule) error {
	if rule.TunnelType != 0 && rule.TunnelType != protocol.TunnelTypePortForward {
		return fmt.Errorf("nftables only supports direct port forwarding (tunnel type %d not supported)", rule.TunnelType)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rules[rule.ID] = rule
	if err := e.reconcileLocked(); err != nil {
		return err
	}
	if rule.SpeedLimitMbps > 0 {
		e.tc.ApplySpeedLimit(rule.ID, rule.OutInterface, rule.SpeedLimitMbps)
	} else {
		e.tc.DeleteSpeedLimit(rule.ID)
	}
	return nil
}

// Delete removes a rule and updates nftables state.
func (e *NftablesEngine) Delete(ruleID int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.rules[ruleID]; !ok {
		return nil
	}
	delete(e.rules, ruleID)
	delete(e.prevIn, ruleID)
	delete(e.prevOut, ruleID)
	e.tc.DeleteSpeedLimit(ruleID)
	return e.reconcileLocked()
}

// Sync replaces all nftables-managed rules atomically.
func (e *NftablesEngine) Sync(rules []protocol.ForwardRule) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	next := make(map[int64]protocol.ForwardRule, len(rules))
	for _, r := range rules {
		if r.TunnelType != 0 && r.TunnelType != protocol.TunnelTypePortForward {
			return fmt.Errorf("rule %d (%s): nftables only supports direct port forwarding", r.ID, r.Name)
		}
		next[r.ID] = r
	}
	// Clean tc rules for removed rules
	for oldID := range e.rules {
		if _, exists := next[oldID]; !exists {
			e.tc.DeleteSpeedLimit(oldID)
			delete(e.prevIn, oldID)
			delete(e.prevOut, oldID)
		}
	}
	e.rules = next
	if err := e.reconcileLocked(); err != nil {
		return err
	}
	for _, r := range e.rules {
		if r.SpeedLimitMbps > 0 {
			e.tc.ApplySpeedLimit(r.ID, r.OutInterface, r.SpeedLimitMbps)
		} else {
			e.tc.DeleteSpeedLimit(r.ID)
		}
	}
	return nil
}

type resolvedTarget struct {
	ip   net.IP
	port uint16
	isV6 bool
}

func resolveFirstTarget(raw string) (resolvedTarget, error) {
	first := strings.TrimSpace(strings.Split(raw, ",")[0])
	if first == "" {
		return resolvedTarget{}, fmt.Errorf("empty target address")
	}
	host, portStr, err := net.SplitHostPort(first)
	if err != nil {
		return resolvedTarget{}, fmt.Errorf("invalid target %q: %w", first, err)
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum <= 0 || portNum > 65535 {
		return resolvedTarget{}, fmt.Errorf("invalid target port %q", portStr)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		ips, err := net.LookupIP(host)
		if err != nil || len(ips) == 0 {
			return resolvedTarget{}, fmt.Errorf("resolve target %q: %w", host, err)
		}
		ip = ips[0]
		for _, cand := range ips {
			if cand.To4() != nil {
				ip = cand
				break
			}
		}
	}
	if ip4 := ip.To4(); ip4 != nil {
		return resolvedTarget{ip: ip4, port: uint16(portNum), isV6: false}, nil
	}
	return resolvedTarget{ip: ip.To16(), port: uint16(portNum), isV6: true}, nil
}

func parseProtocols(proto string) []byte {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "udp":
		return []byte{unix.IPPROTO_UDP}
	case "both":
		return []byte{unix.IPPROTO_TCP, unix.IPPROTO_UDP}
	default:
		return []byte{unix.IPPROTO_TCP}
	}
}

func (e *NftablesEngine) reconcileLocked() error {
	conn, err := nftables.New()
	if err != nil {
		return fmt.Errorf("open nftables netlink: %w", err)
	}

	var v4Rules []resolvedRule
	var v6Rules []resolvedRule
	for _, r := range e.rules {
		target, err := resolveFirstTarget(r.TargetAddr)
		if err != nil {
			return fmt.Errorf("rule %d (%s): %w", r.ID, r.Name, err)
		}
		rr := resolvedRule{rule: r, target: target}
		if target.isV6 {
			v6Rules = append(v6Rules, rr)
		} else {
			v4Rules = append(v4Rules, rr)
		}
	}

	ensureIPForwarding(len(v6Rules) > 0)

	if err := e.syncFamily(conn, nftTableV4, nftables.TableFamilyIPv4, unix.NFPROTO_IPV4, v4Rules); err != nil {
		return err
	}
	if err := e.syncFamily(conn, nftTableV6, nftables.TableFamilyIPv6, unix.NFPROTO_IPV6, v6Rules); err != nil {
		return err
	}
	return conn.Flush()
}

type resolvedRule struct {
	rule   protocol.ForwardRule
	target resolvedTarget
}

func (e *NftablesEngine) syncFamily(
	conn *nftables.Conn,
	tableName string,
	family nftables.TableFamily,
	nfProto uint32,
	items []resolvedRule,
) error {
	// Delete old table if present so counters/rules are clean and conflict-free.
	tables, err := conn.ListTablesOfFamily(family)
	if err == nil {
		for _, t := range tables {
			if t.Name == tableName {
				conn.DelTable(t)
				break
			}
		}
	}

	if len(items) == 0 {
		return nil
	}

	tbl := conn.AddTable(&nftables.Table{
		Family: family,
		Name:   tableName,
	})

	pre := conn.AddChain(&nftables.Chain{
		Name:     "prerouting",
		Table:    tbl,
		Type:     nftables.ChainTypeNAT,
		Hooknum:  nftables.ChainHookPrerouting,
		Priority: nftables.ChainPriorityNATDest,
	})
	post := conn.AddChain(&nftables.Chain{
		Name:     "postrouting",
		Table:    tbl,
		Type:     nftables.ChainTypeNAT,
		Hooknum:  nftables.ChainHookPostrouting,
		Priority: nftables.ChainPriorityNATSource,
	})
	fwd := conn.AddChain(&nftables.Chain{
		Name:     "forward",
		Table:    tbl,
		Type:     nftables.ChainTypeFilter,
		Hooknum:  nftables.ChainHookForward,
		Priority: nftables.ChainPriorityFilter,
		Policy:   &e.tablePolicy,
	})

	for _, item := range items {
		r := item.rule
		mark := fwmarkForRule(r.ID)
		markBytes := binaryutil.NativeEndian.PutUint32(mark)
		inPortBytes := binaryutil.BigEndian.PutUint16(uint16(r.InPort))
		outPortBytes := binaryutil.BigEndian.PutUint16(item.target.port)

		for _, l4 := range parseProtocols(r.Protocol) {
			protoTag := "tcp"
			if l4 == unix.IPPROTO_UDP {
				protoTag = "udp"
			}
			inTag := []byte(fmt.Sprintf("flux:in:%d:%s", r.ID, protoTag))

			conn.AddRule(&nftables.Rule{
				Table:    tbl,
				Chain:    pre,
				UserData: inTag,
				Exprs: []expr.Any{
					&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
					&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{l4}},
					// Transport header destination port sits at offset 2 (2 bytes) for both TCP & UDP
					&expr.Payload{
						DestRegister: 1,
						Base:         expr.PayloadBaseTransportHeader,
						Offset:       2,
						Len:          2,
					},
					&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: inPortBytes},
					&expr.Counter{},
					&expr.Immediate{Register: 1, Data: markBytes},
					&expr.Meta{Key: expr.MetaKeyMARK, SourceRegister: true, Register: 1},
					&expr.Immediate{Register: 1, Data: item.target.ip},
					&expr.Immediate{Register: 2, Data: outPortBytes},
					&expr.NAT{
						Type:        expr.NATTypeDestNAT,
						Family:      nfProto,
						RegAddrMin:  1,
						RegProtoMin: 2,
						Specified:   true,
					},
				},
			})
		}

		// Masquerade marked packets so return traffic routes back through this node.
		outTag := []byte(fmt.Sprintf("flux:out:%d", r.ID))
		conn.AddRule(&nftables.Rule{
			Table:    tbl,
			Chain:    post,
			UserData: outTag,
			Exprs: []expr.Any{
				&expr.Meta{Key: expr.MetaKeyMARK, Register: 1},
				&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: markBytes},
				&expr.Counter{},
				&expr.Masq{},
			},
		})

		// Explicitly accept marked forwarded packets even if host forward policy is drop.
		conn.AddRule(&nftables.Rule{
			Table: tbl,
			Chain: fwd,
			Exprs: []expr.Any{
				&expr.Meta{Key: expr.MetaKeyMARK, Register: 1},
				&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: markBytes},
				&expr.Verdict{Kind: expr.VerdictAccept},
			},
		})
	}

	return nil
}

// CollectStats reads nftables rule counters for flux_panel_v4 and flux_panel_v6
// and returns incremental byte deltas per rule since the previous collection.
func (e *NftablesEngine) CollectStats() (map[int64]TrafficDelta, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if len(e.rules) == 0 {
		return map[int64]TrafficDelta{}, nil
	}

	conn, err := nftables.New()
	if err != nil {
		return nil, err
	}

	curIn := make(map[int64]uint64)
	curOut := make(map[int64]uint64)

	readTable := func(family nftables.TableFamily, tableName string) {
		tables, err := conn.ListTablesOfFamily(family)
		if err != nil {
			return
		}
		var tbl *nftables.Table
		for _, t := range tables {
			if t.Name == tableName {
				tbl = t
				break
			}
		}
		if tbl == nil {
			return
		}
		chains, err := conn.ListChainsOfTableFamily(family)
		if err != nil {
			return
		}
		for _, ch := range chains {
			if ch.Table.Name != tableName || (ch.Name != "prerouting" && ch.Name != "postrouting") {
				continue
			}
			rules, err := conn.GetRules(tbl, ch)
			if err != nil {
				continue
			}
			for _, r := range rules {
				tag := string(r.UserData)
				if !strings.HasPrefix(tag, "flux:") {
					continue
				}
				parts := strings.Split(tag, ":")
				if len(parts) < 3 {
					continue
				}
				ruleID, err := strconv.ParseInt(parts[2], 10, 64)
				if err != nil {
					continue
				}
				var bytes uint64
				for _, ex := range r.Exprs {
					if c, ok := ex.(*expr.Counter); ok {
						bytes += c.Bytes
					}
				}
				if parts[1] == "in" {
					curIn[ruleID] += bytes
				} else if parts[1] == "out" {
					curOut[ruleID] += bytes
				}
			}
		}
	}

	readTable(nftables.TableFamilyIPv4, nftTableV4)
	readTable(nftables.TableFamilyIPv6, nftTableV6)

	deltas := make(map[int64]TrafficDelta)
	for ruleID := range e.rules {
		var d TrafficDelta
		inNow := curIn[ruleID]
		outNow := curOut[ruleID]
		if inNow >= e.prevIn[ruleID] {
			d.InBytes = inNow - e.prevIn[ruleID]
		} else {
			d.InBytes = inNow
		}
		if outNow >= e.prevOut[ruleID] {
			d.OutBytes = outNow - e.prevOut[ruleID]
		} else {
			d.OutBytes = outNow
		}
		e.prevIn[ruleID] = inNow
		e.prevOut[ruleID] = outNow
		if d.InBytes > 0 || d.OutBytes > 0 {
			deltas[ruleID] = d
		}
	}

	return deltas, nil
}

// Close removes the nftables tables and tc shapers created by this engine.
func (e *NftablesEngine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rules = make(map[int64]protocol.ForwardRule)
	e.tc.CleanupAll()
	conn, err := nftables.New()
	if err != nil {
		return err
	}
	for _, fam := range []nftables.TableFamily{nftables.TableFamilyIPv4, nftables.TableFamilyIPv6} {
		tables, err := conn.ListTablesOfFamily(fam)
		if err != nil {
			continue
		}
		for _, t := range tables {
			if t.Name == nftTableV4 || t.Name == nftTableV6 {
				conn.DelTable(t)
			}
		}
	}
	return conn.Flush()
}
