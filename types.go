package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type PortInfo struct {
	Port          int     `json:"port"`
	Protocol      string  `json:"protocol,omitempty"`
	PID           int32   `json:"pid"`
	Cmdline       string  `json:"cmdline"`
	Exe           string  `json:"exe,omitempty"`
	CWD           string  `json:"cwd"`
	User          string  `json:"user"`
	Name          string  `json:"name"`
	BindAddr      string  `json:"bind_addr"`
	Container     string  `json:"container,omitempty"`
	CreateTime    int64   `json:"create_time_ms"`
	CPUPercent    float64 `json:"cpu_percent"`
	CPUValid      bool    `json:"cpu_valid"`
	MemRSS        uint64  `json:"mem_rss_bytes"`
	Protected     bool    `json:"protected"`
	ProtectReason string  `json:"protect_reason,omitempty"`
	Ignored       bool    `json:"-"`
	Ports         []int   `json:"-"` // grouped view: all ports held by this PID
}

// Process exit codes so scripts can distinguish an outcome from a refusal.
const (
	exitOK      = 0
	exitNothing = 1
	exitBlocked = 2
	exitTimeout = 3
)

// refreshInterval paces the background rescan; --refresh can override it.
var refreshInterval = 3 * time.Second

// Overridden at build time by the release workflow:
// go build -ldflags "-X main.version=v1.2.3".
var version = "v0.5.0"

var commonDevPorts = []int{3000, 3001, 3002, 4000, 5000, 5001, 8000, 5173, 8001, 8080, 8081, 9000, 9090}

// Ports above 1024 that belong to the OS or a built-in Windows service.
// Killing these breaks RPC, networking, discovery, or remote access.
var protectedPorts = map[int]string{
	135:  "Windows RPC endpoint mapper",
	137:  "NetBIOS name service",
	138:  "NetBIOS datagram service",
	139:  "NetBIOS session service",
	445:  "SMB file sharing",
	593:  "RPC over HTTP",
	1900: "SSDP/UPnP discovery",
	2869: "Windows ICS / UPnP host",
	3389: "Remote Desktop (RDP)",
	3702: "WS-Discovery",
	5040: "Windows Connected Devices Platform",
	5353: "mDNS responder",
	5355: "LLMNR responder",
	5357: "WSDAPI (HTTP.sys)",
	5985: "WinRM over HTTP",
	5986: "WinRM over HTTPS",
	7680: "Windows Delivery Optimization",
}

var systemProcessNames = map[string]string{
	"system":              "Windows kernel",
	"system idle process": "Windows idle process",
	"registry":            "Windows registry",
	"memory compression":  "Windows memory manager",
	"smss.exe":            "Windows session manager",
	"csrss.exe":           "Windows client/server runtime",
	"wininit.exe":         "Windows start-up",
	"winlogon.exe":        "Windows logon",
	"services.exe":        "Windows service control manager",
	"lsass.exe":           "Windows local security authority",
	"svchost.exe":         "Windows service host",
	"fontdrvhost.exe":     "Windows font driver host",
	"dwm.exe":             "Windows desktop window manager",
	"spoolsv.exe":         "Windows print spooler",
	"audiodg.exe":         "Windows audio device graph",
	"msmpeng.exe":         "Windows Defender",
	"nissrv.exe":          "Windows Defender network inspection",
}

// Windows accounts that own OS services; gopsutil reports a raw SID when it
// cannot resolve the name.
var systemUsers = map[string]string{
	"system":                        "SYSTEM",
	"nt authority\\system":          "SYSTEM",
	"s-1-5-18":                      "SYSTEM",
	"local service":                 "LOCAL SERVICE",
	"nt authority\\local service":   "LOCAL SERVICE",
	"s-1-5-19":                      "LOCAL SERVICE",
	"network service":               "NETWORK SERVICE",
	"nt authority\\network service": "NETWORK SERVICE",
	"s-1-5-20":                      "NETWORK SERVICE",
	"root":                          "root",
}

// Palette. A cool graphite ramp tinted toward the socket table it renders, with
// a single teal accent for the row you can act on and ochre reserved for "may not
// kill". Protected rows recede to the dim step instead of shouting in red: the
// eye should land on what you can terminate, not on what you cannot.
var (
	cText   = lipgloss.AdaptiveColor{Light: "#23282E", Dark: "#D3D8DE"}
	cDim    = lipgloss.AdaptiveColor{Light: "#5A636D", Dark: "#9AA3AC"}
	cFaint  = lipgloss.AdaptiveColor{Light: "#69727C", Dark: "#79818A"}
	cAccent = lipgloss.AdaptiveColor{Light: "#16695E", Dark: "#5FB3A4"}
	cNotice = lipgloss.AdaptiveColor{Light: "#8A6A33", Dark: "#C09A5B"}
	cDanger = lipgloss.AdaptiveColor{Light: "#A93B26", Dark: "#E0785F"}
	cRule   = lipgloss.AdaptiveColor{Light: "#D2D8DE", Dark: "#2E343B"}
	cSelBg  = lipgloss.AdaptiveColor{Light: "#E6EAEE", Dark: "#171C22"}
)

var (
	titleStyle  = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
	textStyle   = lipgloss.NewStyle().Foreground(cText)
	dimStyle    = lipgloss.NewStyle().Foreground(cDim)
	faintStyle  = lipgloss.NewStyle().Foreground(cFaint)
	accentStyle = lipgloss.NewStyle().Foreground(cAccent)
	noticeStyle = lipgloss.NewStyle().Foreground(cNotice)
	dangerStyle = lipgloss.NewStyle().Foreground(cDanger)
	ruleStyle   = lipgloss.NewStyle().Foreground(cRule)
	selRowStyle = lipgloss.NewStyle().Foreground(cText).Background(cSelBg)
)

type appMode int

const (
	modeBrowse appMode = iota
	modeCustomInput
	modeConfirm
	modeFilter
	modeHelp
	modeDashboard
)

type killResultMsg struct {
	message string
	err     error
	port    int
	ports   []int
}

// portsMsg carries a rescan off the UI thread. Scanning every TCP connection and
// resolving each owner costs long enough to drop frames if it runs inside Update.
type portsMsg struct {
	ports []PortInfo
	err   error
}

// cpuMsg carries a fast CPU-only sample taken between full rescans.
type cpuMsg struct {
	values map[int32]float64
}

type cpuTickMsg struct{}
type dashboardTickMsg struct{}

type model struct {
	cache         *ProcCache
	ports         []PortInfo
	cursor        int
	height        int
	width         int
	mode          appMode
	textInput     textinput.Model
	spinner       spinner.Model
	selected      *PortInfo
	marked        map[int]int32 // port -> PID for batch kill
	pendingBatch  []PortInfo
	status        string
	quitting      bool
	showPath      bool
	showInfo      bool
	showCWD       bool
	showBind      bool
	grouped       bool
	projectOnly   bool
	projectRoot   string
	treeKill      bool
	protocol      string
	lastClickPort  int
	lastClickAt    time.Time
	dashboardAnim  float64
	killing        bool
	filter        string
	filterHistory []string
	filterHistIdx int
	sortKey       string
	scanning      bool
	scanFailed    bool
	stale         bool
	refreshFail   int
	lastScan      time.Time
	refreshEvery  time.Duration
	noColor       bool
	selectAnchor  int
}

func countProtected(ports []PortInfo) int {
	count := 0
	for _, p := range ports {
		if p.Protected {
			count++
		}
	}
	return count
}

func protectedNotice(p PortInfo) string {
	return fmt.Sprintf("Port %d is protected — %s", p.Port, p.ProtectReason)
}

// Session-0 processes stay unreadable without Administrator rights, so the
// name can legitimately come back empty.
func shortName(p PortInfo) string {
	if name := strings.TrimSpace(p.Name); name != "" {
		return name
	}
	return "(unknown)"
}

func shortCmdline(p PortInfo) string {
	cmdline := strings.TrimSpace(p.Cmdline)
	if cmdline == "" {
		return "(command unavailable)"
	}
	runes := []rune(cmdline)
	if len(runes) > 70 {
		return string(runes[:67]) + "..."
	}
	return cmdline
}

func sortPorts(ports []PortInfo, key string) {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "pid":
		sort.SliceStable(ports, func(i, j int) bool {
			if ports[i].PID != ports[j].PID {
				return ports[i].PID < ports[j].PID
			}
			return ports[i].Port < ports[j].Port
		})
	case "name":
		sort.SliceStable(ports, func(i, j int) bool {
			ni := strings.ToLower(shortName(ports[i]))
			nj := strings.ToLower(shortName(ports[j]))
			if ni != nj {
				return ni < nj
			}
			return ports[i].Port < ports[j].Port
		})
	case "cpu":
		// Unreadable samples sort last rather than as 0.0: a denied read is not an idle process.
		sort.SliceStable(ports, func(i, j int) bool {
			a, b := ports[i], ports[j]
			if a.CPUValid != b.CPUValid {
				return a.CPUValid
			}
			if a.CPUValid && a.CPUPercent != b.CPUPercent {
				return a.CPUPercent > b.CPUPercent
			}
			return a.Port < b.Port
		})
	case "mem":
		sort.SliceStable(ports, func(i, j int) bool {
			if ports[i].MemRSS != ports[j].MemRSS {
				return ports[i].MemRSS > ports[j].MemRSS
			}
			return ports[i].Port < ports[j].Port
		})
	case "uptime":
		sort.SliceStable(ports, func(i, j int) bool {
			if ports[i].CreateTime != ports[j].CreateTime {
				return ports[i].CreateTime < ports[j].CreateTime
			}
			return ports[i].Port < ports[j].Port
		})
	default:
		sort.SliceStable(ports, func(i, j int) bool { return ports[i].Port < ports[j].Port })
	}
}

// parsePortSpec accepts "3000" or an inclusive range "3000-3010".
func parsePortSpec(spec string) ([]int, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, fmt.Errorf("empty port spec")
	}
	if i := strings.Index(spec, "-"); i > 0 && i < len(spec)-1 {
		lo, err1 := strconv.Atoi(strings.TrimSpace(spec[:i]))
		hi, err2 := strconv.Atoi(strings.TrimSpace(spec[i+1:]))
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("invalid range %q", spec)
		}
		if lo < 1 || hi > 65535 || lo > hi {
			return nil, fmt.Errorf("range %d-%d is out of bounds", lo, hi)
		}
		if hi-lo > 1000 {
			return nil, fmt.Errorf("range %d-%d spans more than 1000 ports", lo, hi)
		}
		ports := make([]int, 0, hi-lo+1)
		for p := lo; p <= hi; p++ {
			ports = append(ports, p)
		}
		return ports, nil
	}
	port, err := strconv.Atoi(spec)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("invalid port %q", spec)
	}
	return []int{port}, nil
}
func humanDur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// detailsSuffix renders the process facts appended by the "i" toggle.
func detailsSuffix(p PortInfo) string {
	parts := make([]string, 0, 3)
	if p.CreateTime > 0 {
		parts = append(parts, "up "+humanDur(time.Since(time.UnixMilli(p.CreateTime))))
	}
	if p.MemRSS > 0 {
		parts = append(parts, fmt.Sprintf("%.1fMB", float64(p.MemRSS)/(1024*1024)))
	}
	if p.CPUPercent > 0 {
		parts = append(parts, fmt.Sprintf("%.1f%% cpu", p.CPUPercent))
	}
	return strings.Join(parts, ", ")
}
func padLeft(s string, w int) string {
	if n := lipgloss.Width(s); n < w {
		return strings.Repeat(" ", w-n) + s
	}
	return ansi.Truncate(s, w, "")
}

func padRight(s string, w int) string {
	if n := lipgloss.Width(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return ansi.Truncate(s, w, "")
}

func rule(width int) string {
	if width <= 0 {
		width = 40
	}
	return ruleStyle.Render(strings.Repeat("─", width))
}

// markerCell keeps the marker column exactly two cells wide even in terminals that
// disagree about the glyph's width.
func markerCell(glyph string, style lipgloss.Style) string {
	s := style.Render(glyph)
	return s + strings.Repeat(" ", max(0, markerW-lipgloss.Width(s)))
}
func portsOf(rows []PortInfo) []int {
	out := make([]int, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Port)
	}
	return out
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// errText adds the actionable hint for the failure users actually hit.
func errText(err error) string {
	msg := err.Error()
	if strings.Contains(msg, "Access is denied") {
		return msg + " — try running gkport as Administrator"
	}
	return msg
}
