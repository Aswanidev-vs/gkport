package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/fatih/color"
)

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
	sortKey := flag.String("sort", "port", "Sort order for listings: port, pid, or name")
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
	case "", "port", "pid", "name":
	default:
		color.Red("Invalid sort %q: use port, pid, or name", *sortKey)
		os.Exit(1)
	}
	if *jsonOut && *csvOut {
		color.Red("Use either --json or --csv, not both.")
		os.Exit(1)
	}

	if *jsonOut || *csvOut {
		ports, err := scanListeningPorts()
		if err != nil {
			color.Red("Error: %s", err)
			os.Exit(1)
		}
		sortPorts(ports, *sortKey)
		if *jsonOut {
			printJSON(ports)
		} else {
			printCSV(ports)
		}
		return
	}

	if *killName != "" {
		ports, err := scanListeningPorts()
		if err != nil {
			color.Red("Error: %s", err)
			os.Exit(1)
		}
		killByName(*killName, ports, *yes, *dryRun)
		return
	}

	if *killPortStr != "" {
		portNums, err := parsePortSpec(*killPortStr)
		if err != nil {
			color.Red("Invalid port: %v", err)
			os.Exit(1)
		}
		killPortNumbers(portNums, *yes, *dryRun)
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
			if killPorts(ports, *dryRun) > 0 {
				os.Exit(1)
			}
		}
		return
	}

	ports, err := scanListeningPorts()
	if err != nil {
		color.Red("Error: %s", err)
		os.Exit(1)
	}

	sortPorts(ports, *sortKey)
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
