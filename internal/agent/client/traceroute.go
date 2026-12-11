package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"flux-panel-ng/internal/protocol"
)

var validTraceTarget = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,253}$`)
var ipv4Re = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
var rttRe = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*ms`)

func runTraceroute(req protocol.TracerouteRequest) protocol.TracerouteResult {
	start := time.Now()
	target := strings.TrimSpace(req.Target)
	proto := strings.ToLower(strings.TrimSpace(req.Protocol))
	if proto != "tcp" && proto != "udp" {
		proto = "icmp"
	}
	port := req.Port
	if (proto == "tcp" || proto == "udp") && (port <= 0 || port > 65535) {
		port = 443
	}

	res := protocol.TracerouteResult{
		Target:   target,
		Protocol: proto,
		Port:     port,
	}

	if !validTraceTarget.MatchString(target) || strings.HasPrefix(target, "-") {
		res.Error = "invalid target host or IP"
		res.DurationMs = time.Since(start).Milliseconds()
		return res
	}

	maxHops := req.MaxHops
	if maxHops <= 0 || maxHops > 30 {
		maxHops = 24
	}

	if ip := net.ParseIP(target); ip != nil {
		res.ResolvedIP = ip.String()
	} else if ips, err := net.LookupIP(target); err == nil && len(ips) > 0 {
		res.ResolvedIP = ips[0].String()
		for _, cand := range ips {
			if cand.To4() != nil {
				res.ResolvedIP = cand.String()
				break
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	// 1. Prefer nexttrace binary if installed on the node
	if ntBin, err := exec.LookPath("nexttrace"); err == nil {
		args := []string{"--json", "-q", "2", "-m", strconv.Itoa(maxHops)}
		switch proto {
		case "tcp":
			args = append(args, "-T", "-p", strconv.Itoa(port))
		case "udp":
			args = append(args, "-U", "-p", strconv.Itoa(port))
		}
		args = append(args, target)
		out, _ := exec.CommandContext(ctx, ntBin, args...).CombinedOutput()
		if hops, ok := parseNextTraceJSON(out); ok && len(hops) > 0 {
			res.Method = "nexttrace"
			res.Hops = hops
			res.DurationMs = time.Since(start).Milliseconds()
			return res
		}
		if len(out) > 0 {
			res.RawOutput = string(out)
		}
	}

	// 2. Fallback to system traceroute (macOS / Linux)
	traceTarget := res.ResolvedIP
	if traceTarget == "" {
		traceTarget = target
	}
	if trBin, err := exec.LookPath("traceroute"); err == nil {
		args := []string{"-n", "-q", "2", "-w", "1", "-m", strconv.Itoa(maxHops)}
		switch proto {
		case "tcp":
			if runtime.GOOS == "darwin" {
				args = append(args, "-P", "tcp", "-p", strconv.Itoa(port))
			} else {
				args = append(args, "-T", "-p", strconv.Itoa(port))
			}
		case "icmp":
			args = append(args, "-I")
		case "udp":
			if port > 0 {
				args = append(args, "-p", strconv.Itoa(port))
			}
		}
		args = append(args, traceTarget)
		out, runErr := exec.CommandContext(ctx, trBin, args...).CombinedOutput()
		hops := parseTracerouteOutput(string(out))
		if len(hops) > 0 {
			res.Method = "traceroute"
			res.RawOutput = string(out)
			res.Hops = hops
			enrichHopsGeo(res.Hops)
			res.DurationMs = time.Since(start).Milliseconds()
			return res
		}
		if runErr != nil && proto == "icmp" {
			res.Error = fmt.Sprintf("traceroute failed: %v", runErr)
		}
	}

	// 3. Non-root fallback when TCP/UDP raw sockets are unavailable:
	// combine unprivileged nexttrace/traceroute path with a direct TCP port handshake probe.
	if proto == "tcp" || proto == "udp" {
		if ntBin, err := exec.LookPath("nexttrace"); err == nil {
			out, _ := exec.CommandContext(ctx, ntBin, "--json", "-q", "2", "-m", strconv.Itoa(maxHops), target).CombinedOutput()
			if hops, ok := parseNextTraceJSON(out); ok && len(hops) > 0 {
				res.Method = "nexttrace (非root降级)"
				res.Hops = hops
				if proto == "tcp" {
					appendTCPProbeIfNeeded(&res, traceTarget, port)
				}
				res.DurationMs = time.Since(start).Milliseconds()
				return res
			}
		}
		if trBin, err := exec.LookPath("traceroute"); err == nil {
			out, _ := exec.CommandContext(ctx, trBin, "-n", "-q", "2", "-w", "1", "-m", strconv.Itoa(maxHops), traceTarget).CombinedOutput()
			hops := parseTracerouteOutput(string(out))
			if len(hops) > 0 {
				res.Method = "traceroute (非root降级)"
				res.Hops = hops
				enrichHopsGeo(res.Hops)
				if proto == "tcp" {
					appendTCPProbeIfNeeded(&res, traceTarget, port)
				}
				res.DurationMs = time.Since(start).Milliseconds()
				return res
			}
		}
	}

	// 4. Fallback to tracepath on minimal Linux distros
	if tpBin, err := exec.LookPath("tracepath"); err == nil {
		out, runErr := exec.CommandContext(ctx, tpBin, "-n", "-m", strconv.Itoa(maxHops), traceTarget).CombinedOutput()
		res.Method = "tracepath"
		res.RawOutput = string(out)
		res.Hops = parseTracerouteOutput(string(out))
		if runErr != nil && len(res.Hops) == 0 {
			res.Error = fmt.Sprintf("tracepath failed: %v", runErr)
		}
		enrichHopsGeo(res.Hops)
		res.DurationMs = time.Since(start).Milliseconds()
		return res
	}

	if res.Error == "" {
		res.Error = "route trace failed (TCP/UDP SYN trace requires root/CAP_NET_RAW on this node)"
	}
	res.DurationMs = time.Since(start).Milliseconds()
	return res
}

func appendTCPProbeIfNeeded(res *protocol.TracerouteResult, targetIP string, port int) {
	addr := net.JoinHostPort(targetIP, strconv.Itoa(port))
	t0 := time.Now()
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	rtt := float64(time.Since(t0).Microseconds()) / 1000.0
	if err != nil {
		return
	}
	_ = c.Close()
	if len(res.Hops) > 0 {
		last := &res.Hops[len(res.Hops)-1]
		if last.IP == targetIP {
			last.LatencyMs = rtt
			if last.Org != "" {
				last.Org += fmt.Sprintf(" (TCP:%d 握手可达)", port)
			} else {
				last.Org = fmt.Sprintf("TCP:%d 握手可达", port)
			}
		}
	}
}

func parseNextTraceJSON(raw []byte) ([]protocol.TraceHop, bool) {
	// nexttrace --json prints a JSON object with Hops: [][]HopAttempt
	var doc struct {
		Hops [][]struct {
			Success  bool    `json:"Success"`
			Address  struct {
				IP string `json:"IP"`
			} `json:"Address"`
			Hostname string  `json:"Hostname"`
			TTL      int     `json:"TTL"`
			RTT      float64 `json:"RTT"` // nanoseconds or milliseconds depending on version
			Geo      *struct {
				Asnumber string `json:"asnumber"`
				Country  string `json:"country"`
				Prov     string `json:"prov"`
				City     string `json:"city"`
				Owner    string `json:"owner"`
				ISP      string `json:"isp"`
			} `json:"Geo"`
		} `json:"Hops"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc.Hops) == 0 {
		return nil, false
	}
	hops := make([]protocol.TraceHop, 0, len(doc.Hops))
	for idx, attempts := range doc.Hops {
		hop := protocol.TraceHop{TTL: idx + 1}
		var sumRTT float64
		var okCount, totalCount int
		for _, a := range attempts {
			totalCount++
			if a.TTL > 0 {
				hop.TTL = a.TTL
			}
			if a.Success && a.Address.IP != "" {
				okCount++
				if hop.IP == "" {
					hop.IP = a.Address.IP
					hop.Host = a.Hostname
				}
				rttMs := a.RTT
				if rttMs > 10000 { // nanoseconds -> ms
					rttMs = rttMs / 1e6
				}
				sumRTT += rttMs
				if a.Geo != nil && hop.Location == "" {
					if a.Geo.Asnumber != "" {
						hop.ASN = "AS" + strings.TrimPrefix(strings.ToUpper(a.Geo.Asnumber), "AS")
					}
					parts := nonEmptyParts(a.Geo.Country, a.Geo.Prov, a.Geo.City)
					hop.Location = strings.Join(parts, " ")
					if a.Geo.ISP != "" {
						hop.Org = a.Geo.ISP
					} else {
						hop.Org = a.Geo.Owner
					}
				}
			}
		}
		if okCount == 0 {
			hop.Timeout = true
			hop.LossPct = 100
		} else {
			hop.LatencyMs = sumRTT / float64(okCount)
			if totalCount > 0 {
				hop.LossPct = float64(totalCount-okCount) * 100.0 / float64(totalCount)
			}
		}
		hops = append(hops, hop)
	}
	return hops, true
}

func parseTracerouteOutput(out string) []protocol.TraceHop {
	var hops []protocol.TraceHop
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "traceroute ") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 2 {
			continue
		}
		ttlStr := strings.TrimSuffix(fields[0], ":")
		ttl, err := strconv.Atoi(ttlStr)
		if err != nil || ttl <= 0 {
			continue
		}
		rest := strings.TrimSpace(trimmed[len(fields[0]):])
		hop := protocol.TraceHop{TTL: ttl}

		// Count stars for packet loss estimation
		stars := 0
		for _, f := range fields[1:] {
			if f == "*" {
				stars++
			}
		}

		ipMatch := ipv4Re.FindString(rest)
		if ipMatch == "" {
			hop.Timeout = true
			hop.LossPct = 100
			hops = append(hops, hop)
			continue
		}
		hop.IP = ipMatch

		rttMatches := rttRe.FindAllStringSubmatch(rest, -1)
		if len(rttMatches) > 0 {
			var sum float64
			for _, m := range rttMatches {
				v, _ := strconv.ParseFloat(m[1], 64)
				sum += v
			}
			hop.LatencyMs = sum / float64(len(rttMatches))
		}
		totalProbes := len(rttMatches) + stars
		if totalProbes > 0 && stars > 0 {
			hop.LossPct = float64(stars) * 100.0 / float64(totalProbes)
		}
		hops = append(hops, hop)
	}
	return hops
}

func isPrivateOrReserved(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return true
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified()
}

func enrichHopsGeo(hops []protocol.TraceHop) {
	seen := make(map[string]bool)
	var batch []string
	for i := range hops {
		ip := hops[i].IP
		if ip == "" || hops[i].Timeout {
			continue
		}
		if isPrivateOrReserved(ip) {
			hops[i].Location = "内网 / 保留地址"
			hops[i].Org = "LAN"
			continue
		}
		if !seen[ip] && len(batch) < 40 {
			seen[ip] = true
			batch = append(batch, ip)
		}
	}
	if len(batch) == 0 {
		return
	}

	reqBody, _ := json.Marshal(batch)
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Post("http://ip-api.com/batch?fields=query,status,country,regionName,city,isp,as&lang=zh-CN", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		return
	}
	defer resp.Body.Close()

	var items []struct {
		Query      string `json:"query"`
		Status     string `json:"status"`
		Country    string `json:"country"`
		RegionName string `json:"regionName"`
		City       string `json:"city"`
		ISP        string `json:"isp"`
		AS         string `json:"as"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return
	}

	geoMap := make(map[string]struct {
		asn string
		loc string
		org string
	}, len(items))
	for _, it := range items {
		if it.Status != "success" {
			continue
		}
		asn := ""
		if it.AS != "" {
			asn = strings.Fields(it.AS)[0]
		}
		loc := strings.Join(nonEmptyParts(it.Country, it.RegionName, it.City), " ")
		geoMap[it.Query] = struct {
			asn string
			loc string
			org string
		}{asn: asn, loc: loc, org: it.ISP}
	}

	for i := range hops {
		if g, ok := geoMap[hops[i].IP]; ok {
			hops[i].ASN = g.asn
			hops[i].Location = g.loc
			hops[i].Org = g.org
		}
	}
}

func nonEmptyParts(vals ...string) []string {
	var out []string
	prev := ""
	for _, v := range vals {
		v = strings.TrimSpace(v)
		if v != "" && v != prev {
			out = append(out, v)
			prev = v
		}
	}
	return out
}
