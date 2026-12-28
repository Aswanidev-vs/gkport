package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gnet "github.com/shirou/gopsutil/v3/net"
)

func TestListeningSocket(t *testing.T) {
	tests := []struct {
		name  string
		proto string
		conn  gnet.ConnectionStat
		want  bool
	}{
		{"tcp listen", "tcp", gnet.ConnectionStat{Laddr: gnet.Addr{IP: "127.0.0.1", Port: 3000}, Status: "LISTEN"}, true},
		{"tcp established", "tcp", gnet.ConnectionStat{Laddr: gnet.Addr{IP: "127.0.0.1", Port: 3000}, Status: "ESTABLISHED"}, false},
		{"udp bound", "udp", gnet.ConnectionStat{Laddr: gnet.Addr{IP: "127.0.0.1", Port: 3000}}, true},
		{"udp connected", "udp", gnet.ConnectionStat{Laddr: gnet.Addr{IP: "127.0.0.1", Port: 3000}, Raddr: gnet.Addr{IP: "8.8.8.8", Port: 53}}, false},
		{"zero local port", "udp", gnet.ConnectionStat{}, false},
	}
	for _, tt := range tests {
		if got := listeningSocket(tt.proto, tt.conn); got != tt.want {
			t.Errorf("%s: listeningSocket = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestScanListeningPortsEnrichesOwnListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot bind local listener: %v", err)
	}
	defer ln.Close()

	port := ln.Addr().(*net.TCPAddr).Port
	ports, err := scanListeningPorts()
	if err != nil {
		t.Fatalf("scanListeningPorts: %v", err)
	}
	var found *PortInfo
	for i := range ports {
		if ports[i].Port == port {
			found = &ports[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("own listener on port %d not found", port)
	}
	if found.Protocol != "tcp" {
		t.Errorf("Protocol = %q, want tcp", found.Protocol)
	}
	if found.BindAddr != "127.0.0.1" {
		t.Errorf("BindAddr = %q, want 127.0.0.1", found.BindAddr)
	}
	if found.PID != int32(os.Getpid()) {
		t.Errorf("PID = %d, want %d", found.PID, os.Getpid())
	}
	if !found.CPUValid {
		t.Error("CPUValid = false for own readable process")
	}
}

func TestScanListeningPortsWithProtocols(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot bind local listener: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	uc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port})
	if err != nil {
		t.Skipf("cannot bind local UDP socket: %v", err)
	}
	defer uc.Close()

	tcpOnly, err := scanListeningPortsWith("tcp")
	if err != nil {
		t.Fatalf("scan tcp: %v", err)
	}
	udpOnly, err := scanListeningPortsWith("udp")
	if err != nil {
		t.Fatalf("scan udp: %v", err)
	}
	both, err := scanListeningPortsWith("all")
	if err != nil {
		t.Fatalf("scan all: %v", err)
	}

	matches := func(list []PortInfo, proto string) bool {
		for _, p := range list {
			if p.Port == port && p.Protocol == proto {
				return true
			}
		}
		return false
	}
	if !matches(tcpOnly, "tcp") || matches(tcpOnly, "udp") {
		t.Errorf("tcp scan = %v, want only tcp/%d", tcpOnly, port)
	}
	if !matches(udpOnly, "udp") || matches(udpOnly, "tcp") {
		t.Errorf("udp scan = %v, want only udp/%d", udpOnly, port)
	}
	if !matches(both, "tcp") || !matches(both, "udp") {
		t.Errorf("all scan = %v, want tcp and udp/%d", both, port)
	}

	found, err := findListeningPortWith(port, "udp")
	if err != nil || found == nil || found.Protocol != "udp" {
		t.Errorf("findListeningPortWith(%d, udp) = %v, %v", port, found, err)
	}
	if _, err := scanListeningPortsWith("sctp"); err == nil {
		t.Error("expected error for unsupported protocol")
	}
}

func TestCPUPercentDelta(t *testing.T) {
	tests := []struct {
		before, after, elapsed, want float64
	}{
		{1, 1.5, 1, 50},
		{1, 1, 1, 0},
		{2, 1, 1, 0}, // clock skew must not produce negative CPU
		{1, 1.5, 0, 0},
		{1, 1.5, -1, 0},
	}
	for _, tt := range tests {
		if got := cpuPercentDelta(tt.before, tt.after, tt.elapsed); got != tt.want {
			t.Errorf("cpuPercentDelta(%v,%v,%v) = %v, want %v", tt.before, tt.after, tt.elapsed, got, tt.want)
		}
	}
}

func TestProcCache(t *testing.T) {
	own := int32(os.Getpid())
	other := int32(own + 1000000)
	cache := &ProcCache{}

	first := cache.get(own)
	if first == nil {
		t.Fatal("get(own pid) returned nil")
	}
	if cache.get(own) != first {
		t.Error("ProcCache did not reuse existing process handle")
	}
	if cache.get(other) != nil {
		t.Error("get(nonexistent pid) should return nil")
	}

	values := cache.sampleCPU()
	if _, ok := values[own]; !ok {
		t.Errorf("sampleCPU missing own pid: %v", values)
	}
	msg := cpuSampleCmd(cache)()
	if cpu, ok := msg.(cpuMsg); !ok {
		t.Errorf("cpuSampleCmd returned %T, want cpuMsg", msg)
	} else if _, ok := cpu.values[own]; !ok {
		t.Errorf("cpuSampleCmd values missing own pid: %v", cpu.values)
	}

	cache.forget(own)
	cache.get(own)
	cache.keepAlive(map[int32]bool{other: true})
	cache.mu.Lock()
	remaining := len(cache.procs)
	cache.mu.Unlock()
	if remaining != 0 {
		t.Errorf("keepAlive left %d stale handles", remaining)
	}
}

func TestParseDockerPS(t *testing.T) {
	output := "" +
		"web\t0.0.0.0:3000->3000/tcp, [::]:3000->3000/tcp\n" +
		"api\t127.0.0.1:8080->80/tcp, 9000/tcp\n" +
		"db\t0.0.0.0:5432-5434->5432-5434/tcp\n" +
		"bad\tnot-a-port\n"
	got := parseDockerPS(output)
	want := map[int]string{
		3000: "web",
		8080: "api",
		5432: "db",
		5433: "db",
		5434: "db",
	}
	if len(got) != len(want) {
		t.Fatalf("parseDockerPS = %v, want %v", got, want)
	}
	for port, name := range want {
		if got[port] != name {
			t.Errorf("port %d = %q, want %q", port, got[port], name)
		}
	}
	if empty := parseDockerPS(""); len(empty) != 0 {
		t.Errorf("parseDockerPS(empty) = %v, want empty", empty)
	}
}

func TestApplyDockerContainers(t *testing.T) {
	cache := &DockerCache{
		names:     map[int]string{3000: "web", 8080: "api"},
		fetchedAt: time.Now(),
	}
	ports := []PortInfo{
		{Port: 3000, Name: "com.docker.backend.exe"},
		{Port: 8080, Name: "docker-proxy"},
		{Port: 3000, Name: "node.exe"},
		{Port: 9999, Name: "com.docker.vpnkit"},
	}
	applyDockerContainers(ports, cache)
	if ports[0].Container != "web" {
		t.Errorf("proxy container = %q, want web", ports[0].Container)
	}
	if ports[1].Container != "api" {
		t.Errorf("docker-proxy container = %q, want api", ports[1].Container)
	}
	if ports[2].Container != "" {
		t.Errorf("non-proxy container = %q, want empty", ports[2].Container)
	}
	if ports[3].Container != "" {
		t.Errorf("unpublished port container = %q, want empty", ports[3].Container)
	}
	applyDockerContainers(ports, nil)
}

func TestProjectRoot(t *testing.T) {
	if got := projectRoot(""); got != "" {
		t.Errorf("projectRoot(empty) = %q, want empty", got)
	}
	base := t.TempDir()
	nested := filepath.Join(base, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := projectRoot(nested); got != nested {
		t.Errorf("projectRoot without .git = %q, want %q", got, nested)
	}
	if err := os.WriteFile(filepath.Join(base, ".git"), []byte("gitdir: ../x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := projectRoot(nested); got != base {
		t.Errorf("projectRoot with .git file = %q, want %q", got, base)
	}
	sub := filepath.Join(base, "a")
	if err := os.MkdirAll(filepath.Join(sub, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := projectRoot(nested); got != sub {
		t.Errorf("projectRoot with nearest .git dir = %q, want %q", got, sub)
	}
}

func TestInProjectAndFilterProject(t *testing.T) {
	root := filepath.Join("C:", "work", "proj")
	sibling := filepath.Join("C:", "work", "proj2")
	tests := []struct {
		name string
		info PortInfo
		want bool
	}{
		{"cwd inside", PortInfo{CWD: filepath.Join(root, "web")}, true},
		{"cwd equals root", PortInfo{CWD: root}, true},
		{"cwd mixed case", PortInfo{CWD: filepath.Join(strings.ToUpper(root), "web")}, true},
		{"exe inside", PortInfo{Exe: filepath.Join(root, "node.exe")}, true},
		{"quoted cmdline exe", PortInfo{Cmdline: `"` + filepath.Join(root, "bin", "vite.exe") + `" --port 3000`}, true},
		{"unquoted cmdline exe", PortInfo{Cmdline: filepath.Join(root, "bin", "node.exe") + " index.js"}, true},
		{"bare cmdline name", PortInfo{Cmdline: "node index.js"}, false},
		{"sibling boundary", PortInfo{CWD: filepath.Join(sibling, "web")}, false},
		{"outside", PortInfo{CWD: filepath.Join("C:", "work"), Exe: filepath.Join("D:", "node.exe")}, false},
		{"empty", PortInfo{}, false},
	}
	for _, tt := range tests {
		if got := inProject(tt.info, root); got != tt.want {
			t.Errorf("inProject(%s) = %v, want %v", tt.name, got, tt.want)
		}
	}
	if inProject(PortInfo{CWD: root}, "") {
		t.Error("inProject with empty root should be false")
	}

	ports := []PortInfo{
		{Port: 3000, CWD: filepath.Join(root, "web")},
		{Port: 8080, CWD: sibling},
		{Port: 5173, Exe: filepath.Join(root, "node.exe")},
	}
	got := filterProject(ports, root)
	if len(got) != 2 || got[0].Port != 3000 || got[1].Port != 5173 {
		t.Errorf("filterProject = %v, want ports 3000 and 5173", got)
	}
	if all := filterProject(ports, ""); len(all) != len(ports) {
		t.Errorf("filterProject(empty root) = %v, want all ports", all)
	}
}

func TestScanFailureTracking(t *testing.T) {
	resetScanFailures()
	defer resetScanFailures()
	if scanStale() {
		t.Error("fresh scan state should not be stale")
	}
	for want := 1; want <= 3; want++ {
		if got := recordScanFailure(); got != want {
			t.Errorf("recordScanFailure = %d, want %d", got, want)
		}
		if got := scanStale(); got != (want >= 3) {
			t.Errorf("scanStale after %d failures = %v", want, got)
		}
	}
	for i := 0; i < 5; i++ {
		if got := recordScanFailure(); got != 3 {
			t.Errorf("capped recordScanFailure = %d, want 3", got)
		}
	}
	resetScanFailures()
	if scanStale() || recordScanFailure() != 1 {
		t.Error("resetScanFailures did not clear the counter")
	}
}
