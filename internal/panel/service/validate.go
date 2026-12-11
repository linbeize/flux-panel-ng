package service

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"flux-panel-ng/internal/panel/db"
	"flux-panel-ng/internal/protocol"
)

// validateRemoteAddr checks a comma-separated "host:port" target list.
// Non-admin users may not point forwards at loopback, private, link-local or
// unspecified addresses (prevents using a node to reach its own host or the
// internal network / cloud metadata endpoints). Hostnames are only checked
// lexically; DNS results are not re-validated.
func validateRemoteAddr(raw string, isAdmin bool) error {
	if isAdmin {
		return nil
	}
	targets := strings.Split(raw, ",")
	seen := 0
	for _, t := range targets {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		seen++
		host, portStr, err := net.SplitHostPort(t)
		if err != nil {
			return fmt.Errorf("invalid remote address %q: expected host:port", t)
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("invalid port in remote address %q", t)
		}
		if host == "" {
			return fmt.Errorf("invalid remote address %q: empty host", t)
		}
		if ip := net.ParseIP(host); ip != nil {
			if isRestrictedIP(ip) {
				return fmt.Errorf("remote address %q points to a restricted (internal) address", t)
			}
			continue
		}
		lower := strings.ToLower(strings.TrimSuffix(host, "."))
		if lower == "localhost" || strings.HasSuffix(lower, ".localhost") ||
			strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") {
			return fmt.Errorf("remote address %q points to a restricted (internal) host", t)
		}
	}
	if seen == 0 {
		return fmt.Errorf("remote address is required")
	}
	return nil
}

func isRestrictedIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast()
}

// FirstHost returns the first address of a node's server_ip field, which may list
// several (comma / semicolon / whitespace separated).
func FirstHost(serverIP string) string {
	fields := strings.FieldsFunc(serverIP, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' || r == '，' || r == '；'
	})
	if len(fields) == 0 {
		return strings.TrimSpace(serverIP)
	}
	return fields[0]
}

// normalizeEngine validates a per-rule engine override; "" means follow the tunnel.
func normalizeEngine(e string) (string, error) {
	e = strings.ToLower(strings.TrimSpace(e))
	switch e {
	case "", protocol.EngineAuto, protocol.EngineNftables, protocol.EngineUserspace, protocol.EngineEBPF:
		return e, nil
	}
	return "", fmt.Errorf("unsupported engine %q", e)
}

// effectiveEngine returns the engine a direct-forward rule should use:
// the per-rule override if set, otherwise the tunnel default.
func effectiveEngine(f db.Forward, t db.Tunnel) string {
	if f.Engine != "" {
		return f.Engine
	}
	return t.Engine
}

func hostPort(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}
