# GKPort — Decision Log (ADR)

## ADR-001: Single-file origin, multi-file now
Originally all logic lived in `main.go`. Split into focused files once parallel work and
feature count justified it; package stays `main`.

## ADR-002: Fail-safe protection
A port whose owner cannot be verified is treated as protected. Never kill on a guess;
every skip prints its reason.

## ADR-003: One classifier everywhere
`protectReason()` is the single safety gate for TUI, `--kill`, ranges, `--kill-name`,
`--kill-all`, and `--pid`, so they cannot disagree.

## ADR-004: Windows-only
Process info and killing rely on gopsutil + `taskkill`; cross-platform support is out of scope.

## ADR-005: Graceful before force
Try `taskkill` (WM_CLOSE) with a bounded wait, then escalate to `/F` (and `/T` for trees);
`--force` skips the graceful step.