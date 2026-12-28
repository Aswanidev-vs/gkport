package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
)

func killPID(pid int32) error {
	proc, err := process.NewProcess(pid)
	if err != nil {
		return fmt.Errorf("failed to open process %d: %w", pid, err)
	}

	if err := proc.Kill(); err != nil {
		c := exec.Command("taskkill", "/F", "/PID", strconv.Itoa(int(pid)))
		if fallbackErr := c.Run(); fallbackErr != nil {
			return fallbackErr
		}
	}

	return nil
}

// portStillListening reports whether a TCP socket is still in LISTEN on portNum.
// It reads only the connection table: the full rescan that also resolves every
// owner process is far too heavy to run as a poll.
func portStillListening(portNum int) bool {
	conns, err := net.Connections("tcp")
	if err != nil {
		return true
	}
	for _, conn := range conns {
		if conn.Status == "LISTEN" && int(conn.Laddr.Port) == portNum {
			return true
		}
	}
	return false
}

// waitPortGone blocks until the port leaves the TCP table (or the timeout
// expires). Windows releases a terminated process's sockets asynchronously,
// so an immediate rescan would still find the dead owner's LISTEN entry with
// an unresolvable name and render it as "(unknown)". The delay backs off because
// the socket is almost always gone within the first poll or two.
func waitPortGone(portNum int, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for delay := 50 * time.Millisecond; ; delay *= 2 {
		if !portStillListening(portNum) || !time.Now().Before(deadline) {
			return
		}
		time.Sleep(min(delay, 250*time.Millisecond))
	}
}

func killPortByNumber(portNum int) (*PortInfo, error) {
	info, err := findListeningPort(portNum)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, fmt.Errorf("port %d is not listening", portNum)
	}
	if info.PID <= 0 {
		return nil, fmt.Errorf("port %d has no associated PID", portNum)
	}
	if info.Protected {
		return nil, fmt.Errorf("port %d is protected: %s", info.Port, info.ProtectReason)
	}
	if err := killPID(info.PID); err != nil {
		return nil, err
	}
	waitPortGone(portNum, 3*time.Second)
	return info, nil
}

// killPorts terminates every unprotected port, reporting the ones it refuses
// to touch so the skip is never silent. It returns the number of failed kills.
// A PID that owns several ports is killed once.
func killPorts(ports []PortInfo, dryRun bool) int {
	killed := make(map[int32]bool)
	failed := 0
	for _, p := range ports {
		if p.Protected {
			color.Yellow("⚠ Skipped port %d: %s", p.Port, p.ProtectReason)
			continue
		}
		if dryRun {
			color.Cyan("[dry-run] Would kill PID %d (port %d)", p.PID, p.Port)
			continue
		}
		if killed[p.PID] {
			color.Yellow("Note: PID %d already terminated (also owned port %d)", p.PID, p.Port)
			continue
		}
		if err := killPID(p.PID); err != nil {
			color.Red("Failed to kill PID %d (port %d): %v", p.PID, p.Port, err)
			failed++
			continue
		}
		killed[p.PID] = true
		color.Green("Killed PID %d (port %d)", p.PID, p.Port)
	}
	return failed
}
func readYesNo(prompt string) bool {
	color.Yellow("%s? (y/N): ", prompt)
	var confirm string
	fmt.Scanln(&confirm)
	return strings.EqualFold(strings.TrimSpace(confirm), "y")
}

// killPortNumbers resolves each requested port and kills the unprotected ones,
// refusing protected ports loudly. Exits 1 when nothing ended up killable.
func killPortNumbers(portNums []int, autoYes, dryRun bool) {
	var targets []PortInfo
	for _, portNum := range portNums {
		info, err := findListeningPort(portNum)
		if err != nil {
			color.Red("Error: %v", err)
			os.Exit(1)
		}
		if info == nil {
			color.Yellow("Port %d is not currently listening.", portNum)
			continue
		}
		if info.Protected {
			color.Red("⚠ Refusing to kill port %d: %s.", info.Port, info.ProtectReason)
			continue
		}
		targets = append(targets, *info)
	}
	if len(targets) == 0 {
		os.Exit(1)
	}

	printPorts(targets)
	if !autoYes && !dryRun && !readYesNo(fmt.Sprintf("Kill %d port(s)", len(targets))) {
		return
	}
	if killPorts(targets, dryRun) > 0 {
		os.Exit(1)
	}
}

// killByName kills every listening port whose owning process name matches
// exactly (case-insensitive); protected matches are skipped loudly.
func killByName(name string, ports []PortInfo, autoYes, dryRun bool) {
	name = strings.TrimSpace(name)
	var matched []PortInfo
	for _, p := range ports {
		if strings.EqualFold(strings.TrimSpace(p.Name), name) {
			matched = append(matched, p)
		}
	}
	if len(matched) == 0 {
		color.Yellow("No listening port is owned by a process named %q.", name)
		os.Exit(1)
	}

	printPorts(matched)
	if !autoYes && !dryRun && !readYesNo(fmt.Sprintf("Kill %d port(s) owned by %q", len(matched), name)) {
		return
	}
	if killPorts(matched, dryRun) > 0 {
		os.Exit(1)
	}
}
