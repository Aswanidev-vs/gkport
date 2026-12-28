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

func printPorts(ports []PortInfo) {
	if len(ports) == 0 {
		color.Yellow("No developer ports found.")
		return
	}

	color.Cyan("Developer Ports (LISTENING):")
	color.Cyan("Port\tPID\tCmdline\t\tUser")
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
		fmt.Printf("%s\t%s\t%s\t%s%s\n", portStr, pidStr, cmdStr, p.User, mark)
	}
}
func printJSON(ports []PortInfo) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(ports); err != nil {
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
	sortKey := flag.String("sort", "port", "Sort order for listings: port, pid, or name")
	protocol := flag.String("protocol", "tcp", "Socket type to scan: tcp, udp, or all")
	filterCWD := flag.Bool("filter-cwd", false, "Keep only processes whose working directory or executable is in this project")
	pidFlag := flag.Int("pid", 0, "Kill a single process by PID")
	treeFlag := flag.Bool("tree", false, "Terminate the process and its children")
	forceFlag := flag.Bool("force", false, "Skip graceful termination and force kill immediately")
	waitPort := flag.Int("wait", 0, "Block until nothing is listening on PORT, then exit 0")
	waitTimeout := flag.Float64("timeout", 0, "Give up waiting after N seconds (with --wait); 0 means no deadline")
	doctorFlag := flag.Bool("doctor", false, "Print diagnostics (elevation, config, scan) and exit")
	undoFlag := flag.Bool("undo", false, "Relaunch the most recently killed process and exit")
	showVersion := flag.Bool("version", false, "Print version and exit")
	help := flag.Bool("help", false, "Show help")
	// Kept for backwards compatibility: the TUI is already the default view.
	flag.Bool("interactive", false, "Open the interactive Bubble Tea UI (default; kept for compatibility)")
	flag.Parse()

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
		sortPorts(ports, *sortKey)
		if *jsonOut {
			printJSON(ports)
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
		sortPorts(ports, *sortKey)
		if *jsonOut {
			// reuse json path
		}
		printPorts(ports)
		os.Exit(0)
	}

	if *killName != "" {
		ports, err := scanListeningPorts()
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
			os.Exit(1)
		}
		if len(ports) == 0 {
			color.Yellow("No developer ports found.")
			return
		}

		sortPorts(ports, *sortKey)
		printPorts(ports)
		if *dryRun || *yes || readYesNo("Kill ALL unprotected developer ports") {
			if killPorts(ports, *dryRun, !*forceFlag, *treeFlag) > 0 {
				os.Exit(1)
			}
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
	sortPorts(ports, *sortKey)

	// Non-TTY fallback: print a plain table instead of launching Bubble Tea.
	if !isTerminal(os.Stdin) || !isTerminal(os.Stdout) {
		printPorts(ports)
		return
	}
	if err := runInteractive(ports, *sortKey); err != nil {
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
