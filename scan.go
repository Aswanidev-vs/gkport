package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
)

const cpuSampleInterval = 100 * time.Millisecond

// ProcCache keeps gopsutil handles alive across rescans so CPU sampling can
// report the interval delta instead of a lifetime average.
type ProcCache struct {
	mu    sync.Mutex
	procs map[int32]*process.Process
}

func (c *ProcCache) get(pid int32) *process.Process {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.procs == nil {
		c.procs = make(map[int32]*process.Process)
	}
	if proc, ok := c.procs[pid]; ok {
		return proc
	}
	proc, err := process.NewProcess(pid)
	if err != nil {
		return nil
	}
	c.procs[pid] = proc
	return proc
}

func (c *ProcCache) forget(pid int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.procs, pid)
}

func (c *ProcCache) keepAlive(pids map[int32]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for pid := range c.procs {
		if !pids[pid] {
			delete(c.procs, pid)
		}
	}
}

func cpuPercentDelta(before, after, elapsed float64) float64 {
	if elapsed <= 0 {
		return 0
	}
	pct := 100 * (after - before) / elapsed
	if pct < 0 {
		return 0
	}
	return pct
}

func (c *ProcCache) sampleCPU() map[int32]float64 {
	c.mu.Lock()
	procs := make(map[int32]*process.Process, len(c.procs))
	for pid, proc := range c.procs {
		procs[pid] = proc
	}
	c.mu.Unlock()

	start := make(map[int32]float64, len(procs))
	startAt := time.Now()
	for pid, proc := range procs {
		if times, err := proc.Times(); err == nil {
			start[pid] = times.Total()
		} else {
			c.forget(pid)
		}
	}

	time.Sleep(cpuSampleInterval)
	endAt := time.Now()
	elapsed := endAt.Sub(startAt).Seconds()

	values := make(map[int32]float64, len(start))
	for pid, proc := range procs {
		before, ok := start[pid]
		if !ok {
			continue
		}
		times, err := proc.Times()
		if err != nil {
			c.forget(pid)
			continue
		}
		values[pid] = cpuPercentDelta(before, times.Total(), elapsed)
	}
	return values
}

const (
	dockerTimeout = 2 * time.Second
	dockerTTL     = 10 * time.Second
)

var dockerProxyNames = map[string]bool{
	"com.docker.backend": true,
	"com.docker.vpnkit":  true,
	"docker-proxy":       true,
	"dockerd":            true,
}

// DockerCache maps published host ports to container names; an absent or
// stopped Docker daemon yields an empty map rather than an error.
type DockerCache struct {
	mu        sync.Mutex
	names     map[int]string
	fetchedAt time.Time
}

func parseDockerPorts(portsField string) []int {
	var out []int
	for _, mapping := range strings.Split(portsField, ",") {
		mapping = strings.TrimSpace(mapping)
		arrow := strings.Index(mapping, "->")
		if arrow < 0 {
			continue // exposed but not published
		}
		host := mapping[:arrow]
		colon := strings.LastIndex(host, ":")
		if colon < 0 {
			continue
		}
		spec := strings.TrimSpace(host[colon+1:])
		if lo, hi, ok := strings.Cut(spec, "-"); ok {
			start, err1 := strconv.Atoi(lo)
			end, err2 := strconv.Atoi(hi)
			if err1 != nil || err2 != nil || start < 1 || end > 65535 || start > end || end-start > 1000 {
				continue
			}
			for p := start; p <= end; p++ {
				out = append(out, p)
			}
			continue
		}
		if port, err := strconv.Atoi(spec); err == nil && port > 0 && port <= 65535 {
			out = append(out, port)
		}
	}
	return out
}

func parseDockerPS(output string) map[int]string {
	names := make(map[int]string)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name, portsField, ok := strings.Cut(line, "\t")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			continue
		}
		for _, port := range parseDockerPorts(portsField) {
			names[port] = name
		}
	}
	return names
}

func (c *DockerCache) containerNames() map[int]string {
	c.mu.Lock()
	if c.names != nil && time.Since(c.fetchedAt) < dockerTTL {
		names := c.names
		c.mu.Unlock()
		return names
	}
	c.mu.Unlock()

	names := make(map[int]string)
	ctx, cancel := context.WithTimeout(context.Background(), dockerTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "ps", "--format", "{{.Names}}\t{{.Ports}}").Output()
	if err == nil {
		names = parseDockerPS(string(out))
	}

	c.mu.Lock()
	c.names = names
	c.fetchedAt = time.Now()
	c.mu.Unlock()
	return names
}

func applyDockerContainers(ports []PortInfo, c *DockerCache) {
	if c == nil {
		return
	}
	names := c.containerNames()
	if len(names) == 0 {
		return
	}
	for i := range ports {
		proc := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(ports[i].Name)), ".exe")
		if !dockerProxyNames[proc] {
			continue
		}
		if name, ok := names[ports[i].Port]; ok {
			ports[i].Container = name
		}
	}
}

func projectRoot(start string) string {
	if strings.TrimSpace(start) == "" {
		return ""
	}
	dir, err := filepath.Abs(start)
	if err != nil {
		return filepath.Clean(start)
	}
	fallback := dir
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return fallback
		}
		dir = parent
	}
}

func cmdlineExe(cmdline string) string {
	cmdline = strings.TrimSpace(cmdline)
	if cmdline == "" {
		return ""
	}
	if strings.HasPrefix(cmdline, `"`) {
		if end := strings.Index(cmdline[1:], `"`); end >= 0 {
			return cmdline[1 : 1+end]
		}
		return cmdline[1:]
	}
	if i := strings.IndexAny(cmdline, " \t\r\n"); i >= 0 {
		return cmdline[:i]
	}
	return cmdline
}

func withinDir(root, candidate string) bool {
	if root == "" || candidate == "" {
		return false
	}
	sep := string(filepath.Separator)
	root = strings.TrimSuffix(strings.ToLower(filepath.Clean(root)), sep)
	cand := strings.TrimSuffix(strings.ToLower(filepath.Clean(candidate)), sep)
	if rel, err := filepath.Rel(root, cand); err == nil {
		return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+sep))
	}
	return strings.HasPrefix(cand, root+sep)
}

func inProject(p PortInfo, root string) bool {
	if strings.TrimSpace(root) == "" {
		return false
	}
	exeToken := cmdlineExe(p.Cmdline)
	// A bare command name like "node" carries no directory and would match every project.
	if !strings.ContainsAny(exeToken, `/\`) && filepath.VolumeName(exeToken) == "" {
		exeToken = ""
	}
	return withinDir(root, p.CWD) || withinDir(root, p.Exe) || withinDir(root, exeToken)
}

func filterProject(ports []PortInfo, root string) []PortInfo {
	if strings.TrimSpace(root) == "" {
		return ports
	}
	filtered := make([]PortInfo, 0, len(ports))
	for _, p := range ports {
		if inProject(p, root) {
			filtered = append(filtered, p)
		}
	}
	return filtered
}

const staleScanThreshold = 3

var (
	scanFailuresMu sync.Mutex
	scanFailures   int
)

func recordScanFailure() int {
	scanFailuresMu.Lock()
	defer scanFailuresMu.Unlock()
	if scanFailures < staleScanThreshold {
		scanFailures++
	}
	return scanFailures
}

func resetScanFailures() {
	scanFailuresMu.Lock()
	defer scanFailuresMu.Unlock()
	scanFailures = 0
}

func scanStale() bool {
	scanFailuresMu.Lock()
	defer scanFailuresMu.Unlock()
	return scanFailures >= staleScanThreshold
}

func cpuSampleCmd(cache *ProcCache) tea.Cmd {
	return func() tea.Msg {
		if cache == nil {
			return cpuMsg{values: map[int32]float64{}}
		}
		return cpuMsg{values: cache.sampleCPU()}
	}
}

func scanListeningPorts() ([]PortInfo, error) {
	return scanListeningPortsWith("tcp")
}

type portKey struct {
	port     int
	protocol string
}

func listeningSocket(proto string, conn net.ConnectionStat) bool {
	if conn.Laddr.Port == 0 {
		return false
	}
	if proto == "tcp" {
		return conn.Status == "LISTEN"
	}
	// Unconnected UDP sockets are the ones bound to a local port.
	// On Linux gopsutil reports remote IP as "0.0.0.0" or "::" with port 0.
	return conn.Raddr.Port == 0 && (conn.Raddr.IP == "" || conn.Raddr.IP == "0.0.0.0" || conn.Raddr.IP == "::")
}

func scanListeningPortsWith(protocol string) ([]PortInfo, error) {
	proto := strings.ToLower(strings.TrimSpace(protocol))
	if proto == "" {
		proto = "tcp"
	}
	var protos []string
	switch proto {
	case "tcp", "udp":
		protos = []string{proto}
	case "all":
		protos = []string{"tcp", "udp"}
	default:
		recordScanFailure()
		return nil, fmt.Errorf("unsupported protocol %q", protocol)
	}

	portMap := make(map[portKey]PortInfo)
	for _, p := range protos {
		conns, err := net.Connections(p)
		if err != nil {
			recordScanFailure()
			return nil, fmt.Errorf("failed to get %s connections: %w", p, err)
		}
		for _, conn := range conns {
			if !listeningSocket(p, conn) {
				continue
			}

			portNum := int(conn.Laddr.Port)
			key := portKey{port: portNum, protocol: p}
			info := PortInfo{
				Port:     portNum,
				Protocol: p,
				PID:      conn.Pid,
				BindAddr: conn.Laddr.IP,
			}

			if info.PID > 0 {
				if proc, err := process.NewProcess(info.PID); err == nil {
					fillProcessInfo(&info, proc)
				}
			}

			// Dual-stack servers listen on IPv4 and IPv6; keep the entry whose PID
			// we could resolve so the port stays actionable.
			if previous, ok := portMap[key]; ok && previous.PID > 0 {
				continue
			}
			portMap[key] = info
		}
	}

	cfg := loadUserConfig()
	ports := make([]PortInfo, 0, len(portMap))
	for _, info := range portMap {
		if reason := protectReason(info); reason != "" {
			info.Protected = true
			info.ProtectReason = reason
		}
		info.Ignored = isIgnored(info, cfg)
		if info.Ignored {
			continue // ignored rows are hidden from listings and kill targets
		}
		ports = append(ports, info)
	}

	applyDockerContainers(ports, defaultDockerCache)

	sort.Slice(ports, func(i, j int) bool {
		if ports[i].Port != ports[j].Port {
			return ports[i].Port < ports[j].Port
		}
		return ports[i].Protocol < ports[j].Protocol
	})

	resetScanFailures()
	return ports, nil
}

var defaultDockerCache = &DockerCache{}

// Windows denies Cwd/Exe/CPU reads on session-0 or protected processes; a failed
// field must stay blank rather than discard the whole port row.
func fillProcessInfo(info *PortInfo, proc *process.Process) {
	info.Cmdline, _ = proc.Cmdline()
	info.User, _ = proc.Username()
	info.Name, _ = proc.Name()
	info.CreateTime, _ = proc.CreateTime()
	info.CWD, _ = proc.Cwd()
	info.Exe, _ = proc.Exe()
	if cpu, err := proc.CPUPercent(); err == nil {
		info.CPUPercent = cpu
		info.CPUValid = true
	}
	if mi, err := proc.MemoryInfo(); err == nil && mi != nil {
		info.MemRSS = mi.RSS
	}
}

// scanPortsCmd runs a full rescan off the UI thread and reports it through
// portsMsg, so a kill does not freeze the frame that confirms it.
func scanPortsCmd(sortKey, protocol string) tea.Cmd {
	if protocol == "" {
		protocol = "tcp"
	}
	return func() tea.Msg {
		ports, err := scanListeningPortsWith(protocol)
		if err != nil {
			return portsMsg{err: err}
		}
		sortPorts(ports, sortKey)
		return portsMsg{ports: ports}
	}
}

// refreshTickMsg is the heartbeat that keeps an open TUI honest: a port that
// starts or dies elsewhere must appear or disappear without a keypress.
type refreshTickMsg struct{}

func refreshTickCmd() tea.Cmd {
	return tea.Tick(refreshInterval, func(time.Time) tea.Msg { return refreshTickMsg{} })
}

func scanDevPorts() ([]PortInfo, error) {
	allPorts, err := scanListeningPorts()
	if err != nil {
		return nil, err
	}

	devPortSet := make(map[int]struct{}, len(commonDevPorts))
	for _, port := range commonDevPorts {
		devPortSet[port] = struct{}{}
	}

	filtered := make([]PortInfo, 0, len(allPorts))
	for _, info := range allPorts {
		if _, ok := devPortSet[info.Port]; ok {
			filtered = append(filtered, info)
		}
	}

	return filtered, nil
}

func findListeningPort(portNum int) (*PortInfo, error) {
	return findListeningPortWith(portNum, "tcp")
}

func findListeningPortWith(portNum int, protocol string) (*PortInfo, error) {
	ports, err := scanListeningPortsWith(protocol)
	if err != nil {
		return nil, err
	}

	for _, p := range ports {
		if p.Port == portNum {
			port := p
			return &port, nil
		}
	}

	return nil, nil
}
