package main

import (
	"net"
	"os"
	"testing"
)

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
