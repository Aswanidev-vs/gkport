package main

import (
	"fmt"
	"sort"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
)

func scanListeningPorts() ([]PortInfo, error) {
	conns, err := net.Connections("tcp")
	if err != nil {
		return nil, fmt.Errorf("failed to get connections: %w", err)
	}

	portMap := make(map[int]PortInfo)
	for _, conn := range conns {
		if conn.Status != "LISTEN" || conn.Laddr.Port == 0 {
			continue
		}

		portNum := int(conn.Laddr.Port)
		info := PortInfo{
			Port: portNum,
			PID:  conn.Pid,
		}

		if info.PID > 0 {
			proc, err := process.NewProcess(info.PID)
			if err == nil {
				info.Cmdline, _ = proc.Cmdline()
				info.User, _ = proc.Username()
				info.Name, _ = proc.Name()
				info.CreateTime, _ = proc.CreateTime()
				info.CPUPercent, _ = proc.CPUPercent()
				if mi, err := proc.MemoryInfo(); err == nil && mi != nil {
					info.MemRSS = mi.RSS
				}
			}
		}

		// Dual-stack servers listen on IPv4 and IPv6; keep the entry whose PID
		// we could resolve so the port stays actionable.
		if previous, ok := portMap[portNum]; ok && previous.PID > 0 {
			continue
		}
		portMap[portNum] = info
	}

	ports := make([]PortInfo, 0, len(portMap))
	for _, info := range portMap {
		if reason := protectReason(info); reason != "" {
			info.Protected = true
			info.ProtectReason = reason
		}
		ports = append(ports, info)
	}

	sort.Slice(ports, func(i, j int) bool {
		return ports[i].Port < ports[j].Port
	})

	return ports, nil
}

// scanPortsCmd runs a full rescan off the UI thread and reports it through
// portsMsg, so a kill does not freeze the frame that confirms it.
func scanPortsCmd(sortKey string) tea.Cmd {
	return func() tea.Msg {
		ports, err := scanListeningPorts()
		if err != nil {
			return portsMsg{err: err}
		}
		sortPorts(ports, sortKey)
		return portsMsg{ports: ports}
	}
}

// refreshInterval paces the background rescan. A full scan re-resolves every
// owner process through gopsutil, which costs tens of milliseconds on a busy
// machine: probing faster would burn CPU for a table that rarely changes, and
// probing slower would leave a dead socket under the cursor long enough for
// Enter to fire on it.
const refreshInterval = 3 * time.Second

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
	ports, err := scanListeningPorts()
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
