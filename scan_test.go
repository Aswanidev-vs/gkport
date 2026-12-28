package main

import (
	"net"
	"os"
	"testing"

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
