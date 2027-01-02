package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fatih/color"
)

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func printDashboard() {
	total, byPort, byProc, recent := killStats()
	color.Cyan("gkport dashboard (kill telemetry)")
	fmt.Printf("total kills: %d   unique ports: %d   unique processes: %d\n", total, len(byPort), len(byProc))
	fmt.Println()
	color.Cyan("most killed ports")
	for _, e := range topPortEntries(byPort, 5) {
		fmt.Printf("  %-6d %s %d\n", e.key, strings.Repeat("#", e.count), e.count)
	}
	fmt.Println()
	color.Cyan("most killed processes")
	for _, e := range topProcEntries(byProc, 5) {
		fmt.Printf("  %-14s %s %d\n", e.key, strings.Repeat("#", e.count), e.count)
	}
	fmt.Println()
	color.Cyan("recent kills (newest first)")
	if len(recent) == 0 {
		fmt.Println("  none yet")
	} else {
		for _, r := range recent {
			fmt.Printf("  %-6d %-14s %s\n", r.Port, shortName(PortInfo{Name: r.Name}), r.Time)
		}
	}
}

func topPortEntries(m map[int]int, n int) []struct {
	key   int
	count int
} {
	type kv struct {
		key   int
		count int
	}
	items := make([]kv, 0, len(m))
	for k, v := range m {
		items = append(items, kv{k, v})
	}
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].count > items[j-1].count; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
	if len(items) > n {
		items = items[:n]
	}
	out := make([]struct {
		key   int
		count int
	}, len(items))
	for i := range items {
		out[i].key = items[i].key
		out[i].count = items[i].count
	}
	return out
}

func topProcEntries(m map[string]int, n int) []struct {
	key   string
	count int
} {
	type kv struct {
		key   string
		count int
	}
	items := make([]kv, 0, len(m))
	for k, v := range m {
		items = append(items, kv{k, v})
	}
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].count > items[j-1].count; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
	if len(items) > n {
		items = items[:n]
	}
	out := make([]struct {
		key   string
		count int
	}, len(items))
	for i := range items {
		out[i].key = items[i].key
		out[i].count = items[i].count
	}
	return out
}

func printPorts(ports []PortInfo) {
	printPortsWith(ports, false, false)
}

func printPortsWith(ports []PortInfo, showProto, quiet bool) {
	if len(ports) == 0 {
		if !quiet {
			color.Yellow("No developer ports found.")
		}
		return
	}
	if quiet {
		for _, p := range ports {
			fmt.Println(p.Port)
		}
		return
	}
	if showProto {
		color.Cyan("PROTO\tPort\tPID\tCmdline\t\tUser")
	} else {
		color.Cyan("Port\tPID\tCmdline\t\tUser")
	}
	for _, p := range ports {
		portStr := color.YellowString("%d", p.Port)
		pidStr := fmt.Sprintf("%d", p.PID)
		cmdStr := color.GreenString("%s", p.Cmdline)
		mark := ""
		if p.Protected {
			mark = color.RedString("  ⚠ protected")
		}
		if p.Container != "" {
			mark += color.CyanString("  [%s]", p.Container)
		}
		if note := exposureNote(p); note != "" && !p.Protected {
			mark += color.YellowString("  %s", note)
		}
		if showProto {
			fmt.Printf("%s\t%s\t%s\t%s\t%s%s\n", strings.ToUpper(p.Protocol), portStr, pidStr, cmdStr, p.User, mark)
		} else {
			fmt.Printf("%s\t%s\t%s\t%s%s\n", portStr, pidStr, cmdStr, p.User, mark)
		}
	}
}

func filterPortList(ports []PortInfo, portsFlag, filterName string) []PortInfo {
	out := ports
	if strings.TrimSpace(portsFlag) != "" {
		allowed := make(map[int]bool)
		for _, part := range strings.Split(portsFlag, ",") {
			specs, err := parsePortSpec(part)
			if err != nil {
				continue
			}
			for _, p := range specs {
				allowed[p] = true
			}
		}
		filtered := make([]PortInfo, 0, len(out))
		for _, p := range out {
			if allowed[p.Port] {
				filtered = append(filtered, p)
			}
		}
		out = filtered
	}
	if strings.TrimSpace(filterName) != "" {
		filtered := make([]PortInfo, 0, len(out))
		for _, p := range out {
			if strings.EqualFold(strings.TrimSpace(p.Name), strings.TrimSpace(filterName)) {
				filtered = append(filtered, p)
			}
		}
		out = filtered
	}
	return out
}

func watchPortFn(port int, protocol string, timeout float64, asJSON, quiet bool) int {
	deadline := time.Time{}
	if timeout > 0 {
		deadline = time.Now().Add(time.Duration(timeout * float64(time.Second)))
	}
	last := false
	lastPID := int32(0)
	for {
		info, _ := findListeningPortWith(port, protocol)
		nowListening := info != nil
		if nowListening != last || (nowListening && info != nil && info.PID != lastPID) {
			if asJSON {
				payload := map[string]any{"event": "state", "port": port, "listening": nowListening}
				if info != nil {
					payload["pid"] = info.PID
					payload["name"] = info.Name
					payload["user"] = info.User
				}
				payload["time"] = time.Now().Format(time.RFC3339)
				b, _ := json.Marshal(payload)
				fmt.Println(string(b))
			} else if quiet {
				if nowListening {
					fmt.Println(port)
				}
			} else {
				if nowListening && info != nil {
					fmt.Printf("[%s] port %d listening (pid %d, %s)\n", time.Now().Format("15:04:05"), port, info.PID, info.Name)
				} else {
					fmt.Printf("[%s] port %d stopped listening\n", time.Now().Format("15:04:05"), port)
				}
			}
			last = nowListening
			if info != nil {
				lastPID = info.PID
			} else {
				lastPID = 0
			}
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			return exitOK
		}
		time.Sleep(300 * time.Millisecond)
	}
}

type jsonRow struct {
	Port          int      `json:"port"`
	Protocol      string   `json:"protocol,omitempty"`
	PIDs          []int32  `json:"pids"`
	Names         []string `json:"names"`
	Users         []string `json:"users"`
	CPU           *float64 `json:"cpu"`
	Paths         []string `json:"paths,omitempty"`
	Cmdline       string   `json:"cmdline"`
	CWD           string   `json:"cwd"`
	BindAddr      string   `json:"bind_addr"`
	Container     string   `json:"container,omitempty"`
	CreateTime    int64    `json:"create_time_ms"`
	MemRSS        uint64   `json:"mem_rss_bytes"`
	Protected     bool     `json:"protected"`
	ProtectReason string   `json:"protect_reason,omitempty"`
}

func rowPayload(p PortInfo, showProto, showPaths bool) jsonRow {
	pids := []int32{p.PID}
	if p.PID <= 0 {
		pids = []int32{}
	}
	names := []string{}
	if strings.TrimSpace(p.Name) != "" {
		names = append(names, p.Name)
	}
	users := []string{}
	if strings.TrimSpace(p.User) != "" {
		users = append(users, p.User)
	}
	var cpu *float64
	if p.CPUValid {
		v := p.CPUPercent
		cpu = &v
	}
	row := jsonRow{
		Port:          p.Port,
		PIDs:          pids,
		Names:         names,
		Users:         users,
		CPU:           cpu,
		Cmdline:       p.Cmdline,
		CWD:           p.CWD,
		BindAddr:      p.BindAddr,
		Container:     p.Container,
		CreateTime:    p.CreateTime,
		MemRSS:        p.MemRSS,
		Protected:     p.Protected,
		ProtectReason: p.ProtectReason,
	}
	if showProto {
		row.Protocol = p.Protocol
	}
	if showPaths && strings.TrimSpace(p.Exe) != "" {
		row.Paths = []string{p.Exe}
	}
	return row
}

func printJSON(ports []PortInfo) {
	printJSONWith(ports, false, false)
}

func printJSONWith(ports []PortInfo, showProto, showPaths bool) {
	payload := make([]jsonRow, 0, len(ports))
	for _, p := range ports {
		payload = append(payload, rowPayload(p, showProto, showPaths))
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(payload); err != nil {
		color.Red("Error: %v", err)
		os.Exit(1)
	}
}

func printCSV(ports []PortInfo) {
	w := csv.NewWriter(os.Stdout)
	defer w.Flush()
	if err := w.Write([]string{"port", "pid", "name", "user", "protected", "reason"}); err != nil {
		color.Red("Error: %v", err)
		os.Exit(1)
	}
	for _, p := range ports {
		if err := w.Write([]string{
			strconv.Itoa(p.Port),
			strconv.Itoa(int(p.PID)),
			shortName(p),
			p.User,
			strconv.FormatBool(p.Protected),
			p.ProtectReason,
		}); err != nil {
			color.Red("Error: %v", err)
			os.Exit(1)
		}
	}
	if err := w.Error(); err != nil {
		color.Red("Error: %v", err)
		os.Exit(1)
	}
}
func runCLI() {
	killAll := flag.Bool("kill-all", false, "Kill all detected common developer ports")
	killPortStr := flag.String("kill", "", "Kill a specific listening port or range (e.g. --kill=3000 or --kill=3000-3010)")
	killName := flag.String("kill-name", "", "Kill all listening ports owned by a process name (e.g. --kill-name=node.exe)")
	yes := flag.Bool("yes", false, "Bypass confirmation prompts for non-interactive CLI kills")
	// Short form: -y
	flag.BoolVar(yes, "y", false, "Bypass confirmation prompts for non-interactive CLI kills")
	dryRun := flag.Bool("dry-run", false, "Show what would be killed without killing anything")
	jsonOut := flag.Bool("json", false, "Print the port list as JSON and exit")
	csvOut := flag.Bool("csv", false, "Print the port list as CSV and exit")
	listOut := flag.Bool("list", false, "List listening ports and exit")
	flag.BoolVar(listOut, "l", false, "List listening ports and exit")
	quietFlag := flag.Bool("quiet", false, "Print only port numbers (with --list)")
	portsFlag := flag.String("ports", "", "Comma-separated port list or ranges to include")
	filterName := flag.String("filter-name", "", "Keep only processes whose name matches (case-insensitive)")
	sortKey := flag.String("sort", "port", "Sort order for listings: port, pid, name, cpu, mem, uptime")
	protocol := flag.String("protocol", "tcp", "Socket type to scan: tcp, udp, or all")
	filterCWD := flag.Bool("filter-cwd", false, "Keep only processes whose working directory or executable is in this project")
	pidFlag := flag.Int("pid", 0, "Kill a single process by PID")
	treeFlag := flag.Bool("tree", false, "Terminate the process and its children")
	forceFlag := flag.Bool("force", false, "Skip graceful termination and force kill immediately")
	waitPort := flag.Int("wait", 0, "Block until nothing is listening on PORT, then exit 0")
	waitTimeout := flag.Float64("timeout", 0, "Give up waiting after N seconds (with --wait); 0 means no deadline")
	watchPort := flag.Int("watch", 0, "Print a line whenever PORT appears or disappears")
	refreshFlag := flag.Float64("refresh", 0, "Override the TUI rescan interval in seconds")
	noColor := flag.Bool("no-color", false, "Disable coloured output")
	pathsFlag := flag.Bool("paths", false, "Include each process's executable path in JSON")
	doctorFlag := flag.Bool("doctor", false, "Print diagnostics (elevation, config, scan) and exit")
	dashboardFlag := flag.Bool("dashboard", false, "Print a kill-history dashboard (most killed ports/processes) and exit")
	undoFlag := flag.Bool("undo", false, "Relaunch the most recently killed process and exit")
	showVersion := flag.Bool("version", false, "Print version and exit")
	help := flag.Bool("help", false, "Show help")
	// Kept for backwards compatibility: the TUI is already the default view.
	flag.Bool("interactive", false, "Open the interactive Bubble Tea UI (default; kept for compatibility)")
	flag.Parse()
	if *noColor {
		color.NoColor = true
	}
	if *refreshFlag > 0 {
		refreshInterval = time.Duration(*refreshFlag * float64(time.Second))
	}

	if *help {
		printHelp()
		os.Exit(0)
	}
	if *showVersion {
		fmt.Println(version)
		os.Exit(0)
	}
	switch strings.ToLower(strings.TrimSpace(*sortKey)) {
	case "", "port", "pid", "name", "cpu", "mem", "uptime":
	default:
		color.Red("Invalid sort %q: use port, pid, name, cpu, mem, or uptime", *sortKey)
		os.Exit(1)
	}
	switch strings.ToLower(strings.TrimSpace(*protocol)) {
	case "tcp", "udp", "all":
	default:
		color.Red("Invalid protocol %q: use tcp, udp, or all", *protocol)
		os.Exit(1)
	}
	if *jsonOut && *csvOut {
		color.Red("Use either --json or --csv, not both.")
		os.Exit(1)
	}

	if *jsonOut || *csvOut {
		ports, err := scanListeningPortsWith(*protocol)
		if err != nil {
			color.Red("Error: %s", err)
			os.Exit(1)
		}
		if *filterCWD {
			root := projectRoot(".")
			filtered := filterProject(ports, root)
			if len(filtered) > 0 {
				ports = filtered
			} else {
				color.Yellow("No listening process belongs to this project; showing all ports.")
			}
		}
		ports = filterPortList(ports, *portsFlag, *filterName)
		sortPorts(ports, *sortKey)
		if *jsonOut {
			printJSONWith(ports, *protocol == "all", *pathsFlag)
		} else {
			printCSV(ports)
		}
		return
	}

	if *doctorFlag {
		ports, err := scanListeningPortsWith(*protocol)
		scanErr := err
		if err != nil {
			color.Red("Error: %s", err)
		}
		fmt.Println(doctorReport(scanErr))
		if len(ports) > 0 {
			fmt.Printf("scanned %d listening %s port(s)\n", len(ports), *protocol)
		}
		os.Exit(0)
	}
	if *dashboardFlag {
		printDashboard()
		os.Exit(exitOK)
	}
	if *undoFlag {
		rec, err := undoKill()
		if err != nil {
			color.Red("Undo failed: %v", err)
			os.Exit(exitBlocked)
		}
		color.Green("Relaunched PID-class process from port %d (%s)", rec.Port, rec.Name)
		os.Exit(exitOK)
	}
	if *pidFlag != 0 {
		code := exitOK
		if err := killByPID(int32(*pidFlag), *dryRun, !*forceFlag, *treeFlag); err != nil {
			color.Red("Failed to kill PID %d: %v", *pidFlag, err)
			os.Exit(exitBlocked)
		}
		color.Green("Killed PID %d", *pidFlag)
		os.Exit(code)
	}
	if *waitPort != 0 {
		timeout := time.Duration(0)
		if *waitTimeout > 0 {
			timeout = time.Duration(*waitTimeout * float64(time.Second))
		} else {
			timeout = 24 * time.Hour
		}
		os.Exit(waitForPort(*waitPort, *protocol, timeout))
	}
	if *watchPort != 0 {
		os.Exit(watchPortFn(*watchPort, *protocol, *waitTimeout, *jsonOut, *quietFlag))
	}
	if *listOut {
		ports, err := scanListeningPortsWith(*protocol)
		if err != nil {
			color.Red("Error: %s", err)
			os.Exit(1)
		}
		if *filterCWD {
			root := projectRoot(".")
			filtered := filterProject(ports, root)
			if len(filtered) > 0 {
				ports = filtered
			} else {
				color.Yellow("No listening process belongs to this project; showing all ports.")
			}
		}
		ports = filterPortList(ports, *portsFlag, *filterName)
		sortPorts(ports, *sortKey)
		printPortsWith(ports, *protocol == "all", *quietFlag)
		os.Exit(0)
	}

	if *killName != "" {
		ports, err := scanListeningPortsWith(*protocol)
		if err != nil {
			color.Red("Error: %s", err)
			os.Exit(1)
		}
		killByName(*killName, ports, *yes, *dryRun, !*forceFlag, *treeFlag)
		return
	}

	if *killPortStr != "" {
		portNums, err := parsePortSpec(*killPortStr)
		if err != nil {
			color.Red("Invalid port: %v", err)
			os.Exit(1)
		}
		killPortNumbers(portNums, *yes, *dryRun, !*forceFlag, *treeFlag)
		return
	}

	if *killAll {
		ports, err := scanDevPorts()
		if err != nil {
			color.Red("Error: %s", err)
			os.Exit(exitNothing)
		}
		if len(ports) == 0 {
			color.Yellow("No developer ports found.")
			os.Exit(exitNothing)
		}

		sortPorts(ports, *sortKey)
		printPorts(ports)
		if confirmOrDie("Kill ALL unprotected developer ports", *yes, *dryRun) {
			if killPorts(ports, *dryRun, !*forceFlag, *treeFlag) > 0 {
				os.Exit(exitBlocked)
			}
		} else {
			os.Exit(exitBlocked)
		}
		return
	}

	ports, err := scanListeningPortsWith(*protocol)
	if err != nil {
		color.Red("Error: %s", err)
		os.Exit(1)
	}
	if *filterCWD {
		root := projectRoot(".")
		filtered := filterProject(ports, root)
		if len(filtered) > 0 {
			ports = filtered
		} else {
			color.Yellow("No listening process belongs to this project; showing all ports.")
		}
	}
	ports = filterPortList(ports, *portsFlag, *filterName)
	sortPorts(ports, *sortKey)

	// Non-TTY fallback: print a plain table instead of launching Bubble Tea.
	if !isTerminal(os.Stdin) || !isTerminal(os.Stdout) {
		printPortsWith(ports, *protocol == "all", *quietFlag)
		return
	}
	if err := runInteractive(ports, *sortKey, *protocol); err != nil {
		color.Red("Error: %v", err)
		os.Exit(1)
	}
}

func printHelp() {
	fmt.Println("gkport - Developer port lister & killer")
	fmt.Println("")
	fmt.Println("Usage:")
	fmt.Println("  gkport")
	fmt.Println("    [--interactive]")
	fmt.Println("    [--kill=PORT|PORT-PORT]")
	fmt.Println("    [--kill-name=NAME]")
	fmt.Println("    [--kill-all]")
	fmt.Println("    [--json | --csv]")
	fmt.Println("    [--sort=port|pid|name]")
	fmt.Println("    [--dry-run]")
	fmt.Println("    [-y|--yes]")
	fmt.Println("    [--version]")
	fmt.Println("    [--help]")
	fmt.Println("")
	fmt.Println("Default view lists every listening TCP port and refuses to kill OS/system ports")
	fmt.Println("(privileged ports, known Windows service ports, and processes owned by SYSTEM).")
	fmt.Println("--kill accepts a single port or an inclusive range like 3000-3010.")
	fmt.Println("--kill-name kills every port owned by the exact process name given (e.g. node.exe).")
	fmt.Println("--kill-all only targets the common developer ports.")
	fmt.Println("--dry-run prints the kill plan without executing it.")
	fmt.Println("Use -y/--yes to bypass confirmation prompts for non-interactive CLI kills.")
	fmt.Println("")
	fmt.Printf("Version: %s\n", version)
}
