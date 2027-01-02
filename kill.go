package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
)

// taskkillArgs builds the Windows taskkill invocation: graceful sends WM_CLOSE
// without /F, /T extends to child processes, and /F escalates to a hard kill.
func taskkillArgs(pid int32, force, tree bool) []string {
	args := make([]string, 0, 5)
	if force {
		args = append(args, "/F")
	}
	if tree {
		args = append(args, "/T")
	}
	return append(args, "/PID", strconv.Itoa(int(pid)))
}

// waitProcessExit reports whether pid is gone within timeout. It is used to give
// a graceful close a bounded chance to finish before escalating to force.
func waitProcessExit(pid int32, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		proc, err := process.NewProcess(pid)
		if err != nil {
			return true
		}
		running, err := proc.IsRunning()
		if err != nil || !running {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func killProcess(pid int32, graceful, tree bool) error {
	if graceful {
		// A well-behaved app can flush state on WM_CLOSE; one second is enough
		// without making a hung process stall the kill.
		if err := exec.Command("taskkill", taskkillArgs(pid, false, tree)...).Run(); err == nil && waitProcessExit(pid, time.Second) {
			return nil
		}
	}
	if tree {
		// /F /T handles descendants that proc.Kill() alone would orphan.
		if err := exec.Command("taskkill", taskkillArgs(pid, true, true)...).Run(); err == nil {
			return nil
		}
	}

	proc, err := process.NewProcess(pid)
	if err != nil {
		return fmt.Errorf("failed to open process %d: %w", pid, err)
	}
	if err := proc.Kill(); err != nil {
		c := exec.Command("taskkill", taskkillArgs(pid, true, tree)...)
		if fallbackErr := c.Run(); fallbackErr != nil {
			return fallbackErr
		}
	}

	return nil
}

func killPID(pid int32) error {
	return killProcess(pid, false, false)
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
	return killPortByNumberOpts(portNum, false, false)
}

func killPortByNumberOpts(portNum int, graceful, tree bool) (*PortInfo, error) {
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
	if err := killProcess(info.PID, graceful, tree); err != nil {
		return nil, err
	}
	_ = appendKillHistory(KillRecord{Port: info.Port, PID: info.PID, Name: info.Name, Cmdline: info.Cmdline, CWD: info.CWD, Exe: info.Exe, Time: time.Now().Format(time.RFC3339)})
	waitPortGone(portNum, 3*time.Second)
	return info, nil
}

// killPorts terminates every unprotected port, reporting the ones it refuses
// to touch so the skip is never silent. It returns the number of failed kills.
// A PID that owns several ports is killed once.
func killPorts(ports []PortInfo, dryRun, graceful, tree bool) int {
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
		if err := killProcess(p.PID, graceful, tree); err != nil {
			color.Red("Failed to kill PID %d (port %d): %v", p.PID, p.Port, err)
			failed++
			continue
		}
		killed[p.PID] = true
		color.Green("Killed PID %d (port %d)", p.PID, p.Port)
		_ = appendKillHistory(KillRecord{Port: p.Port, PID: p.PID, Name: p.Name, Cmdline: p.Cmdline, CWD: p.CWD, Exe: p.Exe, Time: time.Now().Format(time.RFC3339)})
	}
	return failed
}
func readYesNo(prompt string) bool {
	color.Yellow("%s? (y/N): ", prompt)
	var confirm string
	fmt.Scanln(&confirm)
	return strings.EqualFold(strings.TrimSpace(confirm), "y")
}

// confirmOrDie prompts unless autoYes. Without a terminal and without -y it refuses
// loudly and exits with exitBlocked, because a kill must never be silent.
func confirmOrDie(prompt string, autoYes, dryRun bool) bool {
	if autoYes || dryRun {
		return true
	}
	if !isTerminal(os.Stdin) || !isTerminal(os.Stdout) {
		color.Red("confirmation needs a terminal; use -y to bypass")
		os.Exit(exitBlocked)
	}
	return readYesNo(prompt)
}

// killPortNumbers resolves each requested port and kills the unprotected ones,
// refusing protected ports loudly. Exits 1 when nothing ended up killable.
func killPortNumbers(portNums []int, autoYes, dryRun, graceful, tree bool) {
	var targets []PortInfo
	refused := 0
	for _, portNum := range portNums {
		info, err := findListeningPort(portNum)
		if err != nil {
			color.Red("Error: %v", err)
			os.Exit(exitNothing)
		}
		if info == nil {
			color.Yellow("Port %d is not currently listening.", portNum)
			continue
		}
		if info.Protected {
			color.Red("⚠ Refusing to kill port %d: %s.", info.Port, info.ProtectReason)
			refused++
			continue
		}
		targets = append(targets, *info)
	}
	if len(targets) == 0 {
		if refused > 0 {
			os.Exit(exitBlocked)
		}
		os.Exit(exitNothing)
	}

	printPorts(targets)
	if !confirmOrDie(fmt.Sprintf("Kill %d port(s)", len(targets)), autoYes, dryRun) {
		os.Exit(exitBlocked)
	}
	if killPorts(targets, dryRun, graceful, tree) > 0 {
		os.Exit(exitBlocked)
	}
}

// killByName kills every listening port whose owning process name matches
// exactly (case-insensitive); protected matches are skipped loudly.
func killByName(name string, ports []PortInfo, autoYes, dryRun, graceful, tree bool) {
	name = strings.TrimSpace(name)
	var matched []PortInfo
	refused := 0
	for _, p := range ports {
		if !strings.EqualFold(strings.TrimSpace(p.Name), name) {
			continue
		}
		if p.Protected {
			refused++
			continue
		}
		matched = append(matched, p)
	}
	if len(matched) == 0 {
		if refused > 0 {
			color.Yellow("No killable port is owned by a process named %q (%d protected).", name, refused)
			os.Exit(exitBlocked)
		}
		color.Yellow("No listening port is owned by a process named %q.", name)
		os.Exit(exitNothing)
	}

	printPorts(matched)
	if !confirmOrDie(fmt.Sprintf("Kill %d port(s) owned by %q", len(matched), name), autoYes, dryRun) {
		os.Exit(exitBlocked)
	}
	if killPorts(matched, dryRun, graceful, tree) > 0 {
		os.Exit(exitBlocked)
	}
}

// killTreePID is a convenience wrapper for terminating a process and its children.
func killTreePID(pid int32, graceful bool) error {
	return killProcess(pid, graceful, true)
}

// killByPID kills a single process by PID, honoring dry-run and kill style.
func killByPID(pid int32, dryRun, graceful, tree bool) error {
	if dryRun {
		color.Cyan("[dry-run] Would kill PID %d", pid)
		return nil
	}
	if err := killProcess(pid, graceful, tree); err != nil {
		return err
	}
	_ = appendKillHistory(KillRecord{PID: pid, Time: time.Now().Format(time.RFC3339)})
	return nil
}

// killBatch kills a set of ports with all-or-nothing protection validation: every
// target is re-checked before any process dies, so a protected entry among the
// selection blocks the whole batch instead of a partial kill.
func killBatch(ports []PortInfo, dryRun, graceful, tree bool) (int, int, error) {
	// All-or-nothing: a protected entry anywhere in the selection blocks the batch.
	for _, p := range ports {
		if p.Protected {
			return 0, 0, fmt.Errorf("port %d is protected: %s", p.Port, p.ProtectReason)
		}
		if r := protectReason(p); r != "" {
			return 0, 0, fmt.Errorf("port %d is protected: %s", p.Port, r)
		}
		if info, err := findListeningPort(p.Port); err == nil && info != nil && info.Protected {
			return 0, 0, fmt.Errorf("port %d is now protected: %s", p.Port, info.ProtectReason)
		}
	}

	killed, failed := 0, 0
	seen := make(map[int32]bool)
	for _, p := range ports {
		if p.Protected {
			color.Yellow("⚠ Skipped port %d: %s", p.Port, p.ProtectReason)
			continue
		}
		if dryRun {
			color.Cyan("[dry-run] Would kill PID %d (port %d)", p.PID, p.Port)
			continue
		}
		if seen[p.PID] {
			color.Yellow("Note: PID %d already terminated (also owned port %d)", p.PID, p.Port)
			continue
		}
		seen[p.PID] = true
		if err := killProcess(p.PID, graceful, tree); err != nil {
			color.Red("Failed to kill PID %d (port %d): %v", p.PID, p.Port, err)
			failed++
			continue
		}
		killed++
		color.Green("Killed PID %d (port %d)", p.PID, p.Port)
		_ = appendKillHistory(KillRecord{Port: p.Port, PID: p.PID, Name: p.Name, Cmdline: p.Cmdline, CWD: p.CWD, Exe: p.Exe, Time: time.Now().Format(time.RFC3339)})
	}
	return killed, failed, nil
}

// waitForPort blocks until port frees or the deadline passes, returning exitOK or exitTimeout.
func waitForPort(port int, protocol string, timeout time.Duration) int {
	if protocol == "" {
		protocol = "tcp"
	}
	deadline := time.Now().Add(timeout)
	for {
		if !portStillListeningProto(port, protocol) {
			return exitOK
		}
		if time.Now().After(deadline) {
			return exitTimeout
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// portStillListeningProto is the protocol-aware variant used by waitForPort.
func portStillListeningProto(port int, protocol string) bool {
	conns, err := net.Connections(protocol)
	if err != nil {
		return true
	}
	for _, conn := range conns {
		if int(conn.Laddr.Port) != port {
			continue
		}
		if protocol == "tcp" {
			if conn.Status == "LISTEN" {
				return true
			}
		} else {
			// UDP has no listening state; a socket without a peer is a listener.
			if conn.Raddr.Port == 0 && conn.Raddr.IP == "" {
				return true
			}
		}
	}
	return false
}

// KillRecord stores one terminated process so it can be relaunched by --undo.
type KillRecord struct {
	Port    int    `json:"port"`
	PID     int32  `json:"pid"`
	Name    string `json:"name"`
	Cmdline string `json:"cmdline"`
	CWD     string `json:"cwd"`
	Exe     string `json:"exe"`
	Time    string `json:"time"`
}

func killHistoryPath() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		if home, err := os.UserHomeDir(); err == nil {
			base = filepath.Join(home, ".local", "share")
		} else {
			base = "."
		}
	}
	return filepath.Join(base, "gkport", "history.json")
}

func loadKillHistory() []KillRecord {
	data, err := os.ReadFile(killHistoryPath())
	if err != nil {
		return nil
	}
	var recs []KillRecord
	if err := json.Unmarshal(data, &recs); err != nil {
		return nil
	}
	return recs
}

func writeKillHistory(recs []KillRecord) error {
	path := killHistoryPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func appendKillHistory(rec KillRecord) error {
	recs := loadKillHistory()
	recs = append(recs, rec)
	if len(recs) > 50 {
		recs = recs[len(recs)-50:]
	}
	return writeKillHistory(recs)
}

// killStats aggregates the persisted kill history into counts for the dashboard.
func killStats() (total int, byPort map[int]int, byProc map[string]int, recent []KillRecord) {
	byPort = make(map[int]int)
	byProc = make(map[string]int)
	recs := loadKillHistory()
	total = len(recs)
	for _, r := range recs {
		byPort[r.Port]++
		name := strings.TrimSpace(r.Name)
		if name == "" {
			name = "(unknown)"
		}
		byProc[name]++
	}
	if len(recs) > 10 {
		recent = recs[len(recs)-10:]
	} else {
		recent = recs
	}
	// recent in newest-first order
	out := make([]KillRecord, len(recent))
	for i := range recent {
		out[len(recent)-1-i] = recent[i]
	}
	return total, byPort, byProc, out
}

func undoKill() (KillRecord, error) {
	recs := loadKillHistory()
	if len(recs) == 0 {
		return KillRecord{}, fmt.Errorf("no killed process to undo")
	}
	last := recs[len(recs)-1]
	recs = recs[:len(recs)-1]
	_ = writeKillHistory(recs)
	if strings.TrimSpace(last.Cmdline) == "" {
		return last, fmt.Errorf("process %d has no recorded command line to relaunch", last.PID)
	}
	cmd := exec.Command("cmd", "/C", last.Cmdline)
	if last.CWD != "" {
		cmd.Dir = last.CWD
	}
	if err := cmd.Start(); err != nil {
		return last, err
	}
	return last, nil
}
