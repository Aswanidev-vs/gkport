---
project: gkport
date: 2026-04-24
domain: marketing-and-commerce
surface: read / decide / install
tier: 3
status: active
dial: 2
move: argument
spatial_topology: vertical narrative arc with held product object
temperament: quiet-instrumental
value_key: low-key dark
color_mode: tonal
palette_source: brand/system tokens
font_source: brand/system tokens + authored display
type_class: grotesque display + humanist ui + mono data
motion: crisp mechanical
engine: one instrument grid + teal verdict, everything else recedes
borrowed_from: industrial instrument panels -> restraint and tabular clarity, leaving behind chrome bezels and gauge metaphors
---

# Direction — GKPort

**For / Context:** Windows developers (first-time visitors arriving from GitHub or search) on desktop and phone, scanning for a trustworthy port killer. Repeat users return to copy install commands. Dark-mode default matches the existing site and the terminal world the tool lives in.

**Job in 10s:** Understand that gkport names the owner of every listening port and refuses to kill what it cannot prove is yours — then copy one install command.

**Core tension:** Instrument-grade trust and precision vs. zero-friction comprehension and install.

## Modal Clichés & Decision
- Centered hero + eyebrow pill + two pill buttons + logo strip — **depart**: replaced with a two-column hero that holds the simulated inspection desk as the object of proof.
- 3 identical icon+title+blurb feature cards — **depart**: replaced with a contrast pair (before/after) plus a numbered safety model.
- Dark SaaS with purple/blue glow — **depart**: kept the existing obsidian graphite + teal, no glow blobs, one quiet grid.

## Concept Distribution (Selected vs. Explored)
1. [typicality: high] Standard dark dev-tool landing (hero, features, install) — rejected: no proof, reads like every other CLI page.
2. [typicality: med] Instrument panel: hero holds a live-looking inspection desk; safety rules read as a numbered classifier — **SELECTED**: product is a classifier; the page should feel like one.
3. [typicality: low] Terminal-only page (full-screen TUI replay) — rejected: no install path, too opaque for first-time visitors.

## Identity & Morphological Coordinates
- **Topology / Info model:** Vertical narrative arc; the simulated port desk is the held object in the hero.
- **Temperament / Material:** Quiet-instrumental; flat digital ink on graphite; one teal verdict, one ochre refusal.
- **Dial 2:** Familiar dev-tool mental model; distinctiveness spent on the inspection desk and the numbered refusal rules, quiet everywhere else.
- **Engine / Making rule:** Everything is an instrument reading — tabular, aligned, numbered — which creates trust and rules out marketing gloss.
- **Signature detail:** The `>` row marker and shield glyph, carried from the real TUI into the web desk.
- **Voice register:** Terse and technical; no hype words; copy states facts and exact refusal reasons.

## Identity Isolation Firewall
- **Borrowed principle:** From industrial instrument panels, take restraint, fixed-width tabular alignment, and numbered readings — leaving behind chrome bezels, gauge metaphors, and skeuomorphic dials.
- **Alien sibling blocked:** Corporate SaaS — verify zero leakage of pill navbars, pricing tables, logo walls, fake testimonials, bento grids.

## Color, Type & Motion
- **Palette (existing tokens):** Obsidian graphite ramp (#06090F → #1F2936), teal safe (#5FB3A4 / #84D9C9) for killable/pass, ochre (#D9B06B) for protected/refusal, red-orange (#ED8A72) for errors. WCAG 2.2 AA+ on all measured pairs; APCA supplemental. No palette shift from the original site.
- **Typography:** `font_source` = brand/system tokens + authored display. Body/UI keeps the existing Instrument Sans (brand continuity). Display (headlines) uses Bricolage Grotesque (variable, optical sizing) — chosen for high x-height, tight display tracking, and a grotesque voice that reads as instrument-grade rather than editorial. Data/ports/commands use JetBrains Mono with tabular-nums. Fluid clamp() scale; fallback stacks declared.
- **Motion:** Crisp mechanical — 150–280ms ease-out on hover/focus; no parallax, no loops, no layout-property animation; honors prefers-reduced-motion.

## Material, Proof & Navigation
- **Real material:** The real TUI output, safety classifier, and protected-port lists from main.go — all reused verbatim.
- **Navigation & mobile re-composition:** Sticky topbar; single-page scroll; mobile collapses nav to toggle and hides PID/user columns in tables.
- **State risks:** Empty filter state handled; selected-row state non-color (marker + outline); focus visible; reduced motion.

## Checks & Assumptions
- **Swap test:** Replacing the name breaks the port-specific desk, refusal reasons, and install commands — visual voice alone would not fit a generic product.
- **Brand Fidelity Test:** Colors, mono data type, and dark graphite are unchanged from the original site; only the display face changed (Instrument Sans → Bricolage Grotesque for headlines), with Instrument Sans retained for body. Deviation named and intentional.
- **Anti-attractor check:** Not SaaS slop (no pricing/testimonials/bento) and not the frontend-design quiet-chrome house style (no cream/serif/terracotta, no austere dark-room over-correction beyond the brand's own graphite).
- **Assumptions / Open push points:** Assumes desktop-first visitors; assumes dark default is acceptable; the display face (Bricolage Grotesque) is an authored choice the user may override.
