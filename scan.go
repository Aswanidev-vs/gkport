package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
)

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
	return conn.Raddr.IP == "" && conn.Raddr.Port == 0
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
		return nil, fmt.Errorf("unsupported protocol %q", protocol)
	}

	portMap := make(map[portKey]PortInfo)
	for _, p := range protos {
		conns, err := net.Connections(p)
		if err != nil {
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

	ports := make([]PortInfo, 0, len(portMap))
	for _, info := range portMap {
		if reason := protectReason(info); reason != "" {
			info.Protected = true
			info.ProtectReason = reason
		}
		ports = append(ports, info)
	}

	sort.Slice(ports, func(i, j int) bool {
		if ports[i].Port != ports[j].Port {
			return ports[i].Port < ports[j].Port
		}
		return ports[i].Protocol < ports[j].Protocol
	})

	return ports, nil
}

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
