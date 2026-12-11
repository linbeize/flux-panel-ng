//go:build linux

package engine

import (
	"fmt"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

// TCShaper applies per-rule egress rate limits via Linux `tc` (HTB + fwmark filter).
// If `tc` is missing or lacks CAP_NET_ADMIN, it degrades gracefully with a warning.
type TCShaper struct {
	mu           sync.Mutex
	iface        string
	initialized  bool
	activeRules  map[int64]string // ruleID -> interface name
	tcBinaryPath string
}

// NewTCShaper creates a TCShaper instance.
func NewTCShaper() *TCShaper {
	path, _ := exec.LookPath("tc")
	return &TCShaper{
		activeRules:  make(map[int64]string),
		tcBinaryPath: path,
	}
}

// Available reports whether the `tc` command exists on this host.
func (s *TCShaper) Available() (bool, string) {
	if s.tcBinaryPath == "" {
		return false, "tc command (iproute2) not found"
	}
	return true, "tc available"
}

func (s *TCShaper) detectDefaultInterface() (string, error) {
	out, err := exec.Command("ip", "-o", "-4", "route", "show", "to", "default").Output()
	if err == nil {
		fields := strings.Fields(string(out))
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "dev" {
				return fields[i+1], nil
			}
		}
	}
	out6, err6 := exec.Command("ip", "-o", "-6", "route", "show", "to", "default").Output()
	if err6 == nil {
		fields := strings.Fields(string(out6))
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "dev" {
				return fields[i+1], nil
			}
		}
	}
	return "", fmt.Errorf("could not detect default network interface")
}

func (s *TCShaper) ensureRootQdisc(iface string) error {
	if s.tcBinaryPath == "" {
		return fmt.Errorf("tc binary not available")
	}
	// Check if HTB qdisc 1: already exists
	check := exec.Command(s.tcBinaryPath, "qdisc", "show", "dev", iface)
	if out, err := check.Output(); err == nil && strings.Contains(string(out), "htb 1:") {
		return nil
	}
	// Replace root qdisc with HTB handle 1: default 9999 (unshaped traffic)
	cmd := exec.Command(s.tcBinaryPath, "qdisc", "replace", "dev", iface, "root", "handle", "1:", "htb", "default", "9999")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("tc qdisc replace on %s: %v (%s)", iface, err, strings.TrimSpace(string(out)))
	}
	// Create default unshaped class 1:9999
	_ = exec.Command(s.tcBinaryPath, "class", "replace", "dev", iface, "parent", "1:", "classid", "1:9999", "htb", "rate", "10gbit", "ceil", "10gbit").Run()
	return nil
}

// classIDForRule maps ruleID into a valid 16-bit minor HTB class ID (10..9998).
func classIDForRule(ruleID int64) string {
	minor := (ruleID % 9900) + 10
	return fmt.Sprintf("1:%d", minor)
}

// fwmarkForRule returns the netfilter mark assigned by nftables prerouting.
func fwmarkForRule(ruleID int64) uint32 {
	return 0x10000 + uint32(ruleID)
}

// ApplySpeedLimit configures an HTB class and fwmark filter for ruleID.
func (s *TCShaper) ApplySpeedLimit(ruleID int64, iface string, mbps int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.tcBinaryPath == "" || mbps <= 0 {
		return
	}
	if iface == "" {
		if s.iface == "" {
			detected, err := s.detectDefaultInterface()
			if err != nil {
				log.Printf("[tc] skip speed limit for rule %d: %v", ruleID, err)
				return
			}
			s.iface = detected
		}
		iface = s.iface
	}

	if err := s.ensureRootQdisc(iface); err != nil {
		log.Printf("[tc] warning: %v (speed limit skipped for rule %d)", err, ruleID)
		return
	}

	classID := classIDForRule(ruleID)
	rateStr := strconv.Itoa(mbps) + "mbit"
	if out, err := exec.Command(s.tcBinaryPath, "class", "replace", "dev", iface, "parent", "1:", "classid", classID, "htb", "rate", rateStr, "ceil", rateStr).CombinedOutput(); err != nil {
		log.Printf("[tc] warning: class replace failed for rule %d: %v (%s)", ruleID, err, strings.TrimSpace(string(out)))
		return
	}

	markHex := fmt.Sprintf("0x%x", fwmarkForRule(ruleID))
	// Remove existing filter with same handle before adding
	_ = exec.Command(s.tcBinaryPath, "filter", "del", "dev", iface, "parent", "1:", "protocol", "ip", "prio", "1", "handle", markHex, "fw").Run()
	if out, err := exec.Command(s.tcBinaryPath, "filter", "add", "dev", iface, "parent", "1:", "protocol", "ip", "prio", "1", "handle", markHex, "fw", "flowid", classID).CombinedOutput(); err != nil {
		log.Printf("[tc] warning: filter add failed for rule %d: %v (%s)", ruleID, err, strings.TrimSpace(string(out)))
		return
	}

	s.activeRules[ruleID] = iface
}

// DeleteSpeedLimit removes the tc filter and class associated with ruleID.
func (s *TCShaper) DeleteSpeedLimit(ruleID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	iface, ok := s.activeRules[ruleID]
	if !ok || s.tcBinaryPath == "" {
		return
	}
	delete(s.activeRules, ruleID)

	markHex := fmt.Sprintf("0x%x", fwmarkForRule(ruleID))
	classID := classIDForRule(ruleID)
	_ = exec.Command(s.tcBinaryPath, "filter", "del", "dev", iface, "parent", "1:", "protocol", "ip", "prio", "1", "handle", markHex, "fw").Run()
	_ = exec.Command(s.tcBinaryPath, "class", "del", "dev", iface, "classid", classID).Run()
}

// CleanupAll removes all tracked tc rules.
func (s *TCShaper) CleanupAll() {
	s.mu.Lock()
	ids := make([]int64, 0, len(s.activeRules))
	for id := range s.activeRules {
		ids = append(ids, id)
	}
	s.mu.Unlock()

	for _, id := range ids {
		s.DeleteSpeedLimit(id)
	}
}
