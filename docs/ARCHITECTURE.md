# GKPort — Architecture

## Modules (package main)
- `types.go` — shared types (`PortInfo`, `model`, messages), palette, helpers, exit codes, `sortPorts`.
- `config.go` — built-in and user protection rules, ignore rules, exposure signal, doctor report.
- `scan.go` — socket scanning (tcp/udp/all), process enrichment, `ProcCache` (live CPU), Docker container names, project scoping, stale-scan tracking.
- `kill.go` — process termination (graceful then force, tree), batch validation, kill history/undo, wait-for-port.
- `cli.go` — flag parsing, CLI flows, TTY detection, plain/JSON/CSV output.
- `tui.go` — Bubble Tea model, view, keybindings, live refresh.
- `main.go` — entry point.

## Data flow
1. `scanListeningPortsWith(protocol)` reads `net.Connections`, enriches each owner via gopsutil, applies `protectReason` + user config + ignore filter, resolves Docker container names.
2. CLI prints or launches the TUI with the sorted `[]PortInfo`.
3. Every kill funnels through `protectReason` (TUI, `--kill`, ranges, `--kill-name`, `--kill-all`, `--pid`).
4. After a kill, `waitPortGone` polls the TCP table until the socket releases, preventing a dead owner from lingering as `(unknown)`.

## Key choices
- Fail-safe: an unverifiable owner is protected, never killed.
- Protection is checked before every kill, including inside a batch (all-or-nothing).
- Ignore rules hide rows; protection rules keep them visible but unkillable.