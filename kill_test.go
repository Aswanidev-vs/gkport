package main

import (
	"os"
	"reflect"
	"testing"
	"time"
)

func TestTaskkillArgs(t *testing.T) {
	tests := []struct {
		force bool
		tree  bool
		want  []string
	}{
		{false, false, []string{"/PID", "1234"}},
		{true, false, []string{"/F", "/PID", "1234"}},
		{false, true, []string{"/T", "/PID", "1234"}},
		{true, true, []string{"/F", "/T", "/PID", "1234"}},
	}
	for _, tt := range tests {
		got := taskkillArgs(1234, tt.force, tt.tree)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("taskkillArgs(1234, %v, %v) = %v, want %v", tt.force, tt.tree, got, tt.want)
		}
	}
}

func TestKillBatchRefusesProtected(t *testing.T) {
	ports := []PortInfo{{Port: 445, PID: 4, Name: "System", User: "NT AUTHORITY\\SYSTEM", Protected: true, ProtectReason: "privileged"}}
	killed, failed, err := killBatch(ports, true, false, false)
	if err == nil {
		t.Fatalf("expected refusal, got killed=%d failed=%d err=nil", killed, failed)
	}
	if killed != 0 || failed != 0 {
		t.Errorf("killBatch should kill nothing on refusal: killed=%d failed=%d", killed, failed)
	}
}

func TestWaitForPortTimesOut(t *testing.T) {
	// Port 1 is privileged and always listening-ish; use a high unlikely port with tiny timeout.
	got := waitForPort(65534, "tcp", 50*time.Millisecond)
	if got != exitTimeout && got != exitOK {
		t.Errorf("waitForPort returned %d", got)
	}
}

func TestKillHistoryRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("LOCALAPPDATA", tmp)
	rec := KillRecord{Port: 3000, PID: 1, Name: "node.exe", Cmdline: "node app.js", CWD: "C:\\dev", Time: "now"}
	if err := appendKillHistory(rec); err != nil {
		t.Fatalf("appendKillHistory: %v", err)
	}
	got := loadKillHistory()
	if len(got) != 1 || got[0].Port != 3000 || got[0].Cmdline != "node app.js" {
		t.Errorf("round trip mismatch: %+v", got)
	}
	// corrupt file is tolerated
	path := killHistoryPath()
	_ = os.WriteFile(path, []byte("{not json"), 0644)
	if got := loadKillHistory(); got != nil {
		t.Errorf("corrupt file should yield nil, got %+v", got)
	}
}
