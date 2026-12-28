# Changelog

All notable changes to gkport are documented here (Keep a Changelog format).

## [Unreleased]

### Added
- User protection config (`protect_ports`, `protect_processes`) and ignore lists.
- `--protocol tcp|udp|all`, `--filter-cwd`, `--pid`, `--tree`, `--force`.
- `--wait PORT --timeout N`, `--watch PORT`, `--doctor`, `--undo`.
- `--list`/`-l`, `--quiet`, `--ports`, `--filter-name`, `--paths`, `--no-color`, `--refresh`.
- TUI: batch marks, manual refresh, stale badge, grouped view, project filter, tree kill, help overlay, filter history, click-to-kill, CWD/bind columns.
- JSON payload with sorted arrays and nullable CPU.

### Changed
- `--sort` accepts `cpu`, `mem`, `uptime`.
- Exit codes: 0 killed/freed, 1 nothing to kill, 2 refused/blocked, 3 wait timeout.
- Kill flows try graceful termination before force.