# GKPort — Product Requirements Document

## What
A fast, terminal-based CLI + TUI for Windows developers to discover and kill
development server ports (3000, 8080, 5173, …) or any listening TCP port.

## Who
Windows developers who hit `EADDRINUSE` / "port already in use" and need to
identify the owning process and terminate it without killing the OS.

## In scope
- Scan every LISTENING TCP/UDP port on the machine.
- Show owning PID, process name, user, command line, working directory, bind address, container name, CPU, memory, uptime.
- Refuse privileged (<1024), known Windows service ports, system processes, SYSTEM-owned processes, and unverifiable owners.
- Interactive Bubble Tea TUI and non-interactive CLI modes.
- Kill by port, range, process name, PID, or `--kill-all` dev set, with `--dry-run` and `-y`.
- Machine-readable `--json`/`--csv`, `--wait`, `--watch`, project scoping, Docker container names.

## Out of scope
- Cross-platform (Linux/macOS) support.
- Actual process killing in any non-Windows backend.
- Binding/reserving ports (no reservation semantics).
- GUI or tray application.