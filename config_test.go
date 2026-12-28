package main

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func resetUserConfigCache(t *testing.T) {
	t.Helper()
	old := userConfigCache
	userConfigCache = &struct {
		once sync.Once
		cfg  UserConfig
	}{}
	t.Cleanup(func() { userConfigCache = old })
}

func TestParseUserConfigText(t *testing.T) {
	valid := `# gkport config
protect_ports = [5432, 3306,] # databases
protect_processes = ["postgres", 'MyNode.exe']
ignore_ports = [
  5173,
  3000, # noisy dev server
]
ignore_processes = []
unknown_future_key = ["ignored"]
`
	cfg, problem := parseUserConfigText([]byte(valid))
	if problem != "" {
		t.Fatalf("unexpected problem: %s", problem)
	}
	if !reflect.DeepEqual(cfg.ProtectPorts, []int{5432, 3306}) {
		t.Errorf("ProtectPorts = %v", cfg.ProtectPorts)
	}
	if !reflect.DeepEqual(cfg.ProtectProcesses, []string{"postgres", "MyNode.exe"}) {
		t.Errorf("ProtectProcesses = %v", cfg.ProtectProcesses)
	}
	if !reflect.DeepEqual(cfg.IgnorePorts, []int{5173, 3000}) {
		t.Errorf("IgnorePorts = %v", cfg.IgnorePorts)
	}
	if len(cfg.IgnoreProcesses) != 0 {
		t.Errorf("IgnoreProcesses = %v", cfg.IgnoreProcesses)
	}

	bad := []string{
		"protect_ports = 5432",
		"protect_ports = [0]",
		"protect_ports = [70000]",
		"protect_ports = [\"5432\"]",
		"protect_processes = [postgres]",
		"protect_processes = [\"\"]",
		"protect_ports = [1, 2",
		"protect_ports = [1,,2]",
		"protect_ports = [1, 2] junk",
		"protect_ports = [1]\nprotect_ports = [2]",
		"just some words",
		"protect_ports = [1] ]",
	}
	for _, text := range bad {
		if _, problem := parseUserConfigText([]byte(text)); problem == "" {
			t.Errorf("expected malformed for %q", text)
		}
	}
}

func TestUserConfigPath(t *testing.T) {
	t.Setenv("APPDATA", `C:\Users\dev\AppData\Roaming`)
	t.Setenv("XDG_CONFIG_HOME", `D:\xdg`)
	if got, want := userConfigPath(), filepath.Join(`C:\Users\dev\AppData\Roaming`, "gkport", "config.toml"); got != want {
		t.Errorf("APPDATA path = %q, want %q", got, want)
	}
	t.Setenv("APPDATA", "")
	if got, want := userConfigPath(), filepath.Join(`D:\xdg`, "gkport", "config.toml"); got != want {
		t.Errorf("XDG path = %q, want %q", got, want)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("USERPROFILE", `C:\Users\dev`)
	if got := userConfigPath(); !strings.HasSuffix(got, filepath.Join(".config", "gkport", "config.toml")) {
		t.Errorf("home path = %q", got)
	}
}

func TestReadUserConfigMissingAndMalformed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	cfg := readUserConfig(path)
	if cfg.Problem != "" || cfg.Path != path || len(cfg.ProtectPorts) != 0 {
		t.Errorf("missing config = %+v, want silent empty", cfg)
	}
	if err := os.WriteFile(path, []byte("protect_ports = [oops]"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg = readUserConfig(path)
	if cfg.Problem == "" || cfg.Path != path || len(cfg.ProtectPorts) != 0 {
		t.Errorf("malformed config = %+v, want problem and no rules", cfg)
	}
}

func TestLoadUserConfigCachesAndWarns(t *testing.T) {
	resetUserConfigCache(t)
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	path := userConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("protect_ports = [5432]"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := loadUserConfig()
	if len(cfg.ProtectPorts) != 1 || cfg.ProtectPorts[0] != 5432 || cfg.Problem != "" {
		t.Fatalf("first load = %+v", cfg)
	}
	if err := os.WriteFile(path, []byte("protect_ports = [3306]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if again := loadUserConfig(); !reflect.DeepEqual(again.ProtectPorts, []int{5432}) {
		t.Errorf("config was re-parsed instead of cached: %+v", again)
	}

	resetUserConfigCache(t)
	if err := os.WriteFile(path, []byte("protect_processes = [bad]"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldStderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	badCfg := loadUserConfig()
	w.Close()
	os.Stderr = oldStderr
	out, _ := io.ReadAll(r)
	r.Close()
	if badCfg.Problem == "" || len(badCfg.ProtectProcesses) != 0 {
		t.Errorf("malformed load = %+v", badCfg)
	}
	if !strings.Contains(string(out), "malformed config") {
		t.Errorf("expected warning on stderr, got %q", string(out))
	}
}

func TestIsIgnored(t *testing.T) {
	cfg := UserConfig{
		IgnorePorts:     []int{5173, 3000},
		IgnoreProcesses: []string{"Docker Desktop", "electron.exe"},
	}
	tests := []struct {
		name string
		info PortInfo
		want bool
	}{
		{"ignored port", PortInfo{Port: 5173, PID: 4242, Name: "node.exe"}, true},
		{"ignored process case insensitive", PortInfo{Port: 8080, PID: 4242, Name: "ELECTRON.EXE"}, true},
		{"ignored process stem", PortInfo{Port: 8080, PID: 4242, Exe: `C:\Program Files\Docker\Docker Desktop.exe`}, true},
		{"not ignored", PortInfo{Port: 3001, PID: 4242, Name: "node.exe"}, false},
		{"empty process name", PortInfo{Port: 8080, PID: 4242}, false},
	}
	for _, tt := range tests {
		got := isIgnored(tt.info, cfg)
		if got != tt.want {
			t.Errorf("%s: isIgnored = %v, want %v", tt.name, got, tt.want)
		}
	}
	if isIgnored(PortInfo{Port: 5173}, UserConfig{}) {
		t.Error("empty config ignored a port")
	}

	// A hidden row can still be protected: ignoring is not an exemption.
	resetUserConfigCache(t)
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	path := userConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("protect_ports = [5432]\nignore_ports = [5432]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := PortInfo{Port: 5432, PID: 4242, Name: "postgres.exe"}
	if !isIgnored(p, loadUserConfig()) || protectReason(p) == "" {
		t.Error("ignored protected port lost its protection")
	}
}

func TestIsLANExposedAndExposureNote(t *testing.T) {
	tests := []struct {
		name string
		info PortInfo
		want bool
		note string
	}{
		{"ipv4 wildcard", PortInfo{Port: 3000, Protocol: "tcp", BindAddr: "0.0.0.0"}, true, "⚠ LAN-exposed (0.0.0.0)"},
		{"ipv6 wildcard", PortInfo{Port: 3000, Protocol: "tcp6", BindAddr: "::"}, true, "⚠ LAN-exposed (::)"},
		{"bracketed ipv6 wildcard", PortInfo{Port: 3000, Protocol: "tcp6", BindAddr: "[::]"}, true, "⚠ LAN-exposed ([::])"},
		{"star wildcard", PortInfo{Port: 3000, Protocol: "tcp", BindAddr: "*"}, true, "⚠ LAN-exposed (*)"},
		{"empty bind with protocol", PortInfo{Port: 3000, Protocol: "tcp"}, true, "⚠ LAN-exposed (wildcard)"},
		{"empty bind without protocol", PortInfo{Port: 3000}, false, ""},
		{"loopback ipv4", PortInfo{Port: 3000, Protocol: "tcp", BindAddr: "127.0.0.1"}, false, ""},
		{"loopback ipv6", PortInfo{Port: 3000, Protocol: "tcp6", BindAddr: "::1"}, false, ""},
	}
	for _, tt := range tests {
		if got := isLANExposed(tt.info); got != tt.want {
			t.Errorf("%s: isLANExposed = %v, want %v", tt.name, got, tt.want)
		}
		if got := exposureNote(tt.info); got != tt.note {
			t.Errorf("%s: exposureNote = %q, want %q", tt.name, got, tt.note)
		}
	}
}

func TestDoctorReport(t *testing.T) {
	oldElevated := checkElevated
	t.Cleanup(func() { checkElevated = oldElevated })
	checkElevated = func() bool { return true }
	resetUserConfigCache(t)
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	path := userConfigPath()

	report := doctorReport(nil)
	if !strings.Contains(report, "Administrator: yes") ||
		!strings.Contains(report, path) ||
		!strings.Contains(report, "not found") ||
		!strings.Contains(report, "Scan error: none") {
		t.Errorf("missing config report = %q", report)
	}

	checkElevated = func() bool { return false }
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("protect_ports = [5432]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	report = doctorReport(errString("failed to get connections: access denied"))
	if !strings.Contains(report, "Administrator: no") ||
		!strings.Contains(report, "ok") ||
		!strings.Contains(report, "failed to get connections") {
		t.Errorf("valid config report = %q", report)
	}

	resetUserConfigCache(t)
	if err := os.WriteFile(path, []byte("protect_ports = [bad]"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldStderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	report = doctorReport(nil)
	w.Close()
	os.Stderr = oldStderr
	io.Copy(io.Discard, r)
	r.Close()
	if !strings.Contains(report, "malformed") {
		t.Errorf("malformed config report = %q", report)
	}

	checkElevated = oldElevated
	_ = checkElevated()
}

func TestProtectReasonUserRules(t *testing.T) {
	resetUserConfigCache(t)
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	config := `protect_ports = [5432]
protect_processes = ["POSTGRES", "mysqld.exe"]
`
	path := userConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		info PortInfo
		want []string
	}{
		{"user port", PortInfo{Port: 5432, PID: 4242, Name: "node.exe", User: "dev"},
			[]string{"protect_ports"}},
		{"user process case insensitive", PortInfo{Port: 3000, PID: 4242, Name: "Postgres.EXE", User: "dev"},
			[]string{"protect_processes"}},
		{"user process stem", PortInfo{Port: 3000, PID: 4242, Name: "mysqld.exe", User: "dev"},
			[]string{"protect_processes"}},
		{"both built-in and user", PortInfo{Port: 5432, PID: 0, Name: "node.exe"},
			[]string{"owner PID is not visible", "protect_ports"}},
		{"built-in still applies", PortInfo{Port: 3389, PID: 4242, Name: "TermService"},
			[]string{"Remote Desktop"}},
		{"safe dev server", PortInfo{Port: 3000, PID: 4242, Name: "node.exe", User: "dev"}, nil},
	}
	for _, tt := range tests {
		got := protectReason(tt.info)
		if len(tt.want) == 0 {
			if got != "" {
				t.Errorf("%s: expected safe, got %q", tt.name, got)
			}
			continue
		}
		for _, part := range tt.want {
			if !strings.Contains(got, part) {
				t.Errorf("%s: reason %q missing %q", tt.name, got, part)
			}
		}
	}
}
