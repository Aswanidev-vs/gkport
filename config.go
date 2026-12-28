package main

import (
	"fmt"
	"os"
	"strings"
)

// protectReason explains why a port must not be killed, or returns "" when it
// is safe to terminate.
func protectReason(info PortInfo) string {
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
