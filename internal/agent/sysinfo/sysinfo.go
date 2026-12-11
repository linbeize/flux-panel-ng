package sysinfo

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"flux-panel-ng/internal/agent/engine"
	"flux-panel-ng/internal/protocol"
)

// Version is injected at build time via -ldflags.
var Version = "dev"

var (
	sampleMu     sync.Mutex
	prevCPUTotal uint64
	prevCPUIdle  uint64
	hasCPUSample bool

	prevNetRx    uint64
	prevNetTx    uint64
	prevNetTime  time.Time
	hasNetSample bool
)

// Collect gathers host OS/kernel/memory metrics and forwarding engine capabilities.
func Collect(mgr *engine.Manager) protocol.SystemInfo {
	caps := mgr.ProbeCapabilities()
	memTotal, memUsed := readMemStats()
	return protocol.SystemInfo{
		Version:          Version,
		OS:               runtime.GOOS,
		Arch:             runtime.GOARCH,
		Kernel:           readKernelRelease(),
		CPUCores:         runtime.NumCPU(),
		MemTotalBytes:    memTotal,
		MemUsedBytes:     memUsed,
		UptimeSeconds:    readUptime(),
		SupportedEngines: caps.SupportedEngines,
		NftablesReady:    caps.NftablesReady,
		NftablesReason:   caps.NftablesReason,
		TCReady:          caps.TCReady,
		TCReason:         caps.TCReason,
		EBPFBTFReady:     caps.EBPFBTFReady,
		EBPFReason:       caps.EBPFReason,
	}
}

// CollectHeartbeat returns live host metrics (CPU, memory, disk, load, NIC rates, active conns).
func CollectHeartbeat(nowUnix int64, activeConns int) protocol.HeartbeatPayload {
	memTotal, memUsed := readMemStats()
	diskTotal, diskUsed := readDiskStats()
	rxBps, txBps := readNetRates()
	return protocol.HeartbeatPayload{
		Timestamp:      nowUnix,
		CPUPercent:     readCPUPercent(),
		MemUsedBytes:   memUsed,
		MemTotalBytes:  memTotal,
		DiskUsedBytes:  diskUsed,
		DiskTotalBytes: diskTotal,
		Load1:          readLoad1(),
		ActiveConns:    activeConns,
		NetRxBps:       rxBps,
		NetTxBps:       txBps,
		UptimeSeconds:  readUptime(),
	}
}

func readKernelRelease() string {
	if runtime.GOOS == "linux" {
		if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	if out, err := exec.Command("uname", "-r").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return runtime.GOOS
}

func readUptime() uint64 {
	if runtime.GOOS != "linux" {
		return 0
	}
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	return uint64(v)
}

func readMemStats() (total uint64, used uint64) {
	if runtime.GOOS != "linux" {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.Sys, m.Alloc
	}
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	var memTotalKB, memAvailKB uint64
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			memTotalKB = val
		case "MemAvailable:":
			memAvailKB = val
		}
	}
	total = memTotalKB * 1024
	if memTotalKB >= memAvailKB {
		used = (memTotalKB - memAvailKB) * 1024
	}
	return total, used
}

func readDiskStats() (total uint64, used uint64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil {
		return 0, 0
	}
	bsize := uint64(st.Bsize)
	total = st.Blocks * bsize
	free := st.Bfree * bsize
	if total >= free {
		used = total - free
	}
	return total, used
}

func readLoad1() float64 {
	if runtime.GOOS != "linux" {
		return 0
	}
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[0], 64)
	return v
}

func readCPUPercent() float64 {
	if runtime.GOOS != "linux" {
		return 0
	}
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return 0
		}
		var total, idle uint64
		for i := 1; i < len(fields); i++ {
			v, _ := strconv.ParseUint(fields[i], 10, 64)
			total += v
			if i == 4 || i == 5 { // idle + iowait
				idle += v
			}
		}

		sampleMu.Lock()
		defer sampleMu.Unlock()
		if !hasCPUSample || total <= prevCPUTotal {
			prevCPUTotal = total
			prevCPUIdle = idle
			hasCPUSample = true
			return 0
		}
		dTotal := total - prevCPUTotal
		dIdle := idle - prevCPUIdle
		prevCPUTotal = total
		prevCPUIdle = idle
		if dTotal == 0 {
			return 0
		}
		pct := float64(dTotal-dIdle) * 100.0 / float64(dTotal)
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		return pct
	}
	return 0
}

func readNetRates() (rxBps uint64, txBps uint64) {
	if runtime.GOOS != "linux" {
		return 0, 0
	}
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	var totalRx, totalTx uint64
	for _, line := range strings.Split(string(b), "\n") {
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		iface := strings.TrimSpace(line[:colon])
		if iface == "" || iface == "lo" {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 10 {
			continue
		}
		rx, _ := strconv.ParseUint(fields[0], 10, 64)
		tx, _ := strconv.ParseUint(fields[8], 10, 64)
		totalRx += rx
		totalTx += tx
	}

	now := time.Now()
	sampleMu.Lock()
	defer sampleMu.Unlock()
	if !hasNetSample || totalRx < prevNetRx || totalTx < prevNetTx {
		prevNetRx = totalRx
		prevNetTx = totalTx
		prevNetTime = now
		hasNetSample = true
		return 0, 0
	}
	dt := now.Sub(prevNetTime).Seconds()
	dRx := totalRx - prevNetRx
	dTx := totalTx - prevNetTx
	prevNetRx = totalRx
	prevNetTx = totalTx
	prevNetTime = now
	if dt <= 0.1 {
		return 0, 0
	}
	return uint64(float64(dRx) / dt), uint64(float64(dTx) / dt)
}
