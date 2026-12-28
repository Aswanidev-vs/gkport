package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// UserConfig holds optional rules from config.toml. Problem is non-empty when
// the file exists but could not be parsed, in which case no rules apply.
type UserConfig struct {
	ProtectPorts     []int
	ProtectProcesses []string
	IgnorePorts      []int
	IgnoreProcesses  []string
	Path             string
	Problem          string
}

var userConfigCache = &struct {
	once sync.Once
	cfg  UserConfig
}{}

func userConfigPath() string {
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		return filepath.Join(appData, "gkport", "config.toml")
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "gkport", "config.toml")
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".config", "gkport", "config.toml")
}

// loadUserConfig parses the user config once per process so every port row and
// kill check sees the same rules.
func loadUserConfig() UserConfig {
	userConfigCache.once.Do(func() {
		userConfigCache.cfg = readUserConfig(userConfigPath())
		if userConfigCache.cfg.Problem != "" {
			fmt.Fprintf(os.Stderr, "gkport: ignoring malformed config %s: %s\n", userConfigCache.cfg.Path, userConfigCache.cfg.Problem)
		}
	})
	return userConfigCache.cfg
}

func readUserConfig(path string) UserConfig {
	cfg := UserConfig{Path: path}
	if path == "" {
		return cfg
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg
		}
		cfg.Problem = err.Error()
		return cfg
	}
	parsed, problem := parseUserConfigText(data)
	if problem != "" {
		return UserConfig{Path: path, Problem: problem}
	}
	parsed.Path = path
	return parsed
}

// parseUserConfigText accepts the four known top-level array keys, comments,
// and both single-line and multi-line TOML arrays. Anything else is malformed.
func parseUserConfigText(data []byte) (UserConfig, string) {
	var cfg UserConfig
	seen := make(map[string]bool)
	var buf strings.Builder
	key := ""
	inArray := false
	lineNo := 0
	for _, raw := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		lineNo++
		line := strings.TrimSpace(stripTOMLComment(raw))
		if line == "" {
			continue
		}
		if !inArray {
			idx := strings.IndexByte(line, '=')
			if idx < 0 {
				return UserConfig{}, fmt.Sprintf("line %d: expected key = value", lineNo)
			}
			key = strings.TrimSpace(line[:idx])
			buf.Reset()
			buf.WriteString(strings.TrimSpace(line[idx+1:]))
			inArray = true
		} else {
			buf.WriteByte(' ')
			buf.WriteString(line)
		}
		depth, ok := tomlArrayDepth(buf.String())
		if !ok || depth < 0 {
			return UserConfig{}, fmt.Sprintf("line %d: invalid array syntax for %q", lineNo, key)
		}
		if depth == 0 {
			inArray = false
			if err := applyUserConfigKey(&cfg, key, buf.String(), seen); err != nil {
				return UserConfig{}, fmt.Sprintf("line %d: %v", lineNo, err)
			}
		}
	}
	if inArray {
		return UserConfig{}, fmt.Sprintf("line %d: unterminated array for %q", lineNo, key)
	}
	return cfg, ""
}

func stripTOMLComment(line string) string {
	quote := byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote == '"' && c == '\\' {
			i++
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '#' {
			return line[:i]
		}
	}
	return line
}

// tomlArrayDepth returns the net bracket depth outside quoted strings.
func tomlArrayDepth(s string) (int, bool) {
	quote := byte(0)
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote == '"' && c == '\\' {
			i++
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '[':
			depth++
		case ']':
			depth--
			if depth < 0 {
				return depth, false
			}
		}
	}
	return depth, quote == 0
}

func splitTOMLArray(s string) ([]string, error) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '[' || s[len(s)-1] != ']' {
		return nil, fmt.Errorf("expected an array")
	}
	inner := s[1 : len(s)-1]
	var elems []string
	start := 0
	quote := byte(0)
	depth := 0
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if quote == '"' && c == '\\' {
			i++
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '[':
			depth++
		case ']':
			depth--
			if depth < 0 {
				return nil, fmt.Errorf("unbalanced brackets")
			}
		case ',':
			if depth == 0 {
				elems = append(elems, strings.TrimSpace(inner[start:i]))
				start = i + 1
			}
		}
	}
	if quote != 0 || depth != 0 {
		return nil, fmt.Errorf("unterminated array element")
	}
	last := strings.TrimSpace(inner[start:])
	if last != "" {
		elems = append(elems, last)
	} else if len(elems) == 0 && strings.TrimSpace(inner) != "" {
		return nil, fmt.Errorf("empty array element")
	}
	for _, e := range elems {
		if e == "" {
			return nil, fmt.Errorf("empty array element")
		}
	}
	return elems, nil
}

func parseTOMLString(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		v, err := strconv.Unquote(s)
		if err != nil {
			return "", false
		}
		return strings.TrimSpace(v), true
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.TrimSpace(s[1 : len(s)-1]), true
	}
	return "", false
}

func parseTOMLPort(s string) (int, bool) {
	port, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || port < 1 || port > 65535 {
		return 0, false
	}
	return port, true
}

func applyUserConfigKey(cfg *UserConfig, key, value string, seen map[string]bool) error {
	if key == "" || strings.ContainsAny(key, " \t") {
		return fmt.Errorf("invalid key %q", key)
	}
	if seen[key] {
		return fmt.Errorf("duplicate key %q", key)
	}
	seen[key] = true
	elems, err := splitTOMLArray(value)
	if err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	switch key {
	case "protect_ports", "ignore_ports":
		ports := make([]int, 0, len(elems))
		for _, e := range elems {
			port, ok := parseTOMLPort(e)
			if !ok {
				return fmt.Errorf("%s: invalid port %q", key, e)
			}
			ports = append(ports, port)
		}
		if key == "protect_ports" {
			cfg.ProtectPorts = ports
		} else {
			cfg.IgnorePorts = ports
		}
	case "protect_processes", "ignore_processes":
		names := make([]string, 0, len(elems))
		for _, e := range elems {
			name, ok := parseTOMLString(e)
			if !ok || name == "" {
				return fmt.Errorf("%s: invalid process name %q", key, e)
			}
			names = append(names, name)
		}
		if key == "protect_processes" {
			cfg.ProtectProcesses = names
		} else {
			cfg.IgnoreProcesses = names
		}
	}
	return nil
}

// matchProcess compares names case-insensitively, accepting either "postgres"
// or "postgres.exe" against a process name or executable path.
func matchProcess(info PortInfo, pattern string) bool {
	want := strings.ToLower(strings.TrimSpace(pattern))
	if want == "" {
		return false
	}
	if base := strings.ToLower(processBase(want)); base != "" {
		want = strings.TrimSuffix(base, ".exe")
	}
	for _, cand := range []string{info.Name, info.Exe} {
		cand = strings.TrimSpace(cand)
		if cand == "" {
			continue
		}
		low := strings.ToLower(cand)
		base := strings.TrimSuffix(strings.ToLower(processBase(cand)), ".exe")
		if low == want || base == want {
			return true
		}
	}
	return false
}

// processBase splits on both POSIX and Windows separators so Windows paths in
// tests and configs resolve consistently on non-Windows builds.
func processBase(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// isIgnored reports whether a configured rule hides this row from view. Hiding a
// row grants no kill permission; protection is decided separately.
func isIgnored(p PortInfo, cfg UserConfig) bool {
	for _, port := range cfg.IgnorePorts {
		if port == p.Port {
			return true
		}
	}
	for _, proc := range cfg.IgnoreProcesses {
		if matchProcess(p, proc) {
			return true
		}
	}
	return false
}

// isLANExposed flags listeners bound to a wildcard address. An empty BindAddr
// is only treated as exposed when a protocol is known, so unknown scans do not
// raise a false alarm.
func isLANExposed(p PortInfo) bool {
	addr := strings.TrimSpace(p.BindAddr)
	if addr == "" {
		return strings.TrimSpace(p.Protocol) != ""
	}
	switch addr {
	case "0.0.0.0", "::", "[::]", "*":
		return true
	}
	return false
}

// exposureNote returns a short warning for wildcard listeners, or "" otherwise.
func exposureNote(p PortInfo) string {
	if !isLANExposed(p) {
		return ""
	}
	addr := strings.TrimSpace(p.BindAddr)
	if addr == "" {
		addr = "wildcard"
	}
	return fmt.Sprintf("⚠ LAN-exposed (%s)", addr)
}

func userProtectReason(info PortInfo, cfg UserConfig) string {
	var reasons []string
	for _, port := range cfg.ProtectPorts {
		if port == info.Port {
			reasons = append(reasons, fmt.Sprintf("port %d is in your protect_ports config", port))
			break
		}
	}
	for _, proc := range cfg.ProtectProcesses {
		if matchProcess(info, proc) {
			reasons = append(reasons, fmt.Sprintf("process %q is in your protect_processes config", strings.TrimSpace(proc)))
			break
		}
	}
	return strings.Join(reasons, "; ")
}

// protectReason explains why a port must not be killed, or returns "" when it
// is safe to terminate. User rules append to built-in reasons rather than
// replacing them, so a row covered by both reports both.
func protectReason(info PortInfo) string {
	builtin := builtinProtectReason(info)
	user := userProtectReason(info, loadUserConfig())
	switch {
	case builtin == "":
		return user
	case user == "":
		return builtin
	default:
		return builtin + "; " + user
	}
}

// checkElevated is a var so doctorReport can be tested without real privileges.
var checkElevated = func() bool {
	return isElevated()
}

// doctorReport summarises the environment facts users need when a scan fails.
func doctorReport(scanErr error) string {
	var b strings.Builder
	elevated := "no"
	if checkElevated() {
		elevated = "yes"
	}
	fmt.Fprintf(&b, "Administrator: %s\n", elevated)

	cfg := loadUserConfig()
	switch {
	case cfg.Path == "":
		b.WriteString("Config: unavailable (no config directory)\n")
	case cfg.Problem != "":
		fmt.Fprintf(&b, "Config: %s (malformed: %s; user rules ignored)\n", cfg.Path, cfg.Problem)
	default:
		_, err := os.Stat(cfg.Path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			fmt.Fprintf(&b, "Config: %s (not found; built-in protection only)\n", cfg.Path)
		case err != nil:
			fmt.Fprintf(&b, "Config: %s (%v)\n", cfg.Path, err)
		default:
			fmt.Fprintf(&b, "Config: %s (ok)\n", cfg.Path)
		}
	}

	if scanErr != nil {
		fmt.Fprintf(&b, "Scan error: %s\n", scanErr.Error())
	} else {
		b.WriteString("Scan error: none\n")
	}
	return strings.TrimSpace(b.String())
}

func builtinProtectReason(info PortInfo) string {
	if info.PID <= 0 {
		return "owner PID is not visible (run as Administrator for details)"
	}
	if info.PID == int32(os.Getpid()) || info.PID == int32(os.Getppid()) {
		return "it belongs to gkport or the shell that launched it"
	}
	if info.Port < 1024 {
		return fmt.Sprintf("port %d is a privileged port reserved for OS services", info.Port)
	}
	if what, ok := protectedPorts[info.Port]; ok {
		return what
	}
	// Windows only lets a non-elevated process inspect its own session. Anything
	// running in session 0 (services, lsass, RPC endpoints, antivirus) comes back
	// blank, so we cannot prove it is safe to kill.
	if strings.TrimSpace(info.Name) == "" {
		return "the owning process runs as a Windows service and is not readable without Administrator rights"
	}
	if what, ok := systemProcessNames[strings.ToLower(strings.TrimSpace(info.Name))]; ok {
		return what
	}
	if what, ok := systemUsers[strings.ToLower(strings.TrimSpace(info.User))]; ok {
		return "it is owned by the " + what + " account"
	}
	return ""
}
