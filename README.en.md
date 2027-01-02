# go-qkmj

[正體中文](README.md) | **English**

[![CI & Release](https://github.com/gjchentw/go-qkmj/actions/workflows/release.yml/badge.svg?branch=main)](https://github.com/gjchentw/go-qkmj/actions/workflows/release.yml)
[![Coverage Gate](https://img.shields.io/badge/coverage-%E2%89%A590%25%20(CI%20enforced)-brightgreen)](.github/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/gjchentw/go-qkmj)](go.mod)
[![Go Report Card](https://goreportcard.com/badge/github.com/gjchentw/go-qkmj)](https://goreportcard.com/report/github.com/gjchentw/go-qkmj)
[![Latest Release](https://img.shields.io/github/v/release/gjchentw/go-qkmj?display_name=tag)](https://github.com/gjchentw/go-qkmj/releases)
[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL%20v3-blue.svg)](LICENSE)

> **A modern Go re-architecture of Taiwan 16-tile Mahjong over SSH, Web (HTTPS/WSS), and BBS Telnet terminals — paying tribute to the pioneering 1994 QKMJ tabletop.**
>
> 📖 Read the full historical essay (in Traditional Chinese): **[《QKMJ 發展史：從開創先河的文字牌桌到跨越三十年的回望》](docs/history.md)**

---

## Background & Attribution

In November 1994 — before commercial public internet access (HiNet) or PTT existed in Taiwan — NCTU CS student Hsien-Yu Wu (`sywu` / `candle`) created **QKMJ** from scratch, breaking away from scrolling text MUDs to pioneer full-screen, color, real-time 4-player Taiwanese 16-tile Mahjong on Unix terminals.

Three decades later, the original workstations, `a.out` binaries, and Big5 terminals have faded into history. **`go-qkmj`** is an AI-assisted Go **remake** of QKMJ, striving to faithfully restore 100% of the original 80×24 tabletop experience and design spirit in the era of native UTF-8, SSH, web browsers, and open-source stewardship.

> [!IMPORTANT]
> **Non-Endorsement Notice**: `go-qkmj` is an open-source remake paying tribute to the 1994 classic; it is unaffiliated with, and neither authorized nor endorsed by, the original QKMJ author (`sywu`). While modern tooling and AI lower the barrier to rewriting and cross-platform porting, the 1994 spatial design, pacing, and rule intuition remain irreplaceably human originality.

---

## Highlights

- **Pure Taiwan 16-Tile Mahjong Rules Engine (`internal/rules`)**: Deterministic FSM with flowers, chow/pong/kong/rob-kong, passed-win (過水), Riichi (聽牌), Heavenly/Earthly/Human win, 7-rob-1 & 8 Immortals, multi-ron, 4-round cycle stats, dealer streaks, and classic 5-tier VIP cards.
- **Server-Side Actors & Fair Play (`internal/table`, `internal/lobby`)**: Strict perspective-filtered events (`Hidden Info Projection`) ensure no client — neither table host nor AI bot — can ever inspect wall order, opponents' concealed hands, or other players' claim options.
- **Native UTF-8 Multi-Transport TUI (`internal/tui`, `internal/adapter/`)**:
  - **SSH** (`:2222`, `wish/v2`)
  - **Mandatory-TLS Web Terminal** (`:8443`, `gin` + `go-kittyd` + embedded `xterm.js`)
  - **BBS WSS Telnet Compatibility** (`Sec-WebSocket-Protocol: telnet`): Automatic `GlyphModeWide` + 16-color ANSI + pure VT100 row-diff renderer for clients like Waterball, PttChrome, and PCMan.
  - **Local Solo TUI** (`--local-tui`)
- **Pure-Go SQLite & `rqlite` Raft HA (`internal/store`)**: Zero-CGO SQLite locally; 1-to-3-node `rqlite` Raft HA for horizontal scaling with semantic atomic hand settlement.
- **Optional Gemini AI Bots (`internal/bot`)**: Up to 10 persona-driven AI players (`gemini-decision-2` for decisions, `gemini-3.8-flash` for mood-driven banter) interacting strictly through the same `Player` interface as humans. Disabled automatically when `GEMINI_API_KEY` is unset.

---

## Public Sites

Currently available public `go-qkmj` server (see [docs/sites.md](docs/sites.md) for the full list):

| Site | Web (HTTPS) | BBS WSS (Telnet) | SSH |
|---|---|---|---|
| **qkmj.win** | <https://qkmj.win/> | `wss://qkmj.win` | `ssh go.qkmj.win` |

---

## Quick Start

```bash
# Run server (SSH :2222, HTTPS/WSS :8443, Health :8081, SQLite qkmj.db)
go run ./cmd/qkmj

# Or play locally in your terminal without network gateways
go run ./cmd/qkmj --local-tui

# Connect via SSH
ssh -p 2222 localhost

# Or open in browser (auto self-signed TLS cert by default)
# https://localhost:8443/

# Docker Compose (single-node rqlite 10.10.2 + ghcr.io/gjchentw/go-qkmj:edge)
cp .env.example .env   # optional: customize settings or add API keys
docker compose up -d
docker compose --profile monitoring up -d  # optional Grafana Alloy -> Grafana Cloud
```

---

## Documentation (Traditional Chinese)

Primary documentation is maintained in Traditional Chinese to serve the Taiwanese 16-tile Mahjong and BBS community:

- [docs/sites.md](docs/sites.md) — Live public `go-qkmj` site list (HTTPS / WSS / SSH)
- [docs/history.md](docs/history.md) — Full 30-year history of QKMJ (1994–present)
- [docs/player-guide.md](docs/player-guide.md) — Connection guides (SSH / Web / BBS WSS Telnet), rules & fan table, commands, keybindings
- [docs/deployment.md](docs/deployment.md) — CLI flags & environment variables, Docker / `rqlite` HA, TLS & reverse proxy, Gemini AI setup
- [docs/bot-personas.md](docs/bot-personas.md) — External YAML/JSON AI bot persona customization, Docker hot-reload ops, guardrails & creative authoring guide
- [docs/architecture.md](docs/architecture.md) — Layering, Actor concurrency, hidden-info isolation, VT100 renderer, AI pipeline, TDD workflow
- [CONTRIBUTING.md](CONTRIBUTING.md) — Project spirit, 100% fidelity boundary, and free-form feedback
- [SECURITY.md](SECURITY.md) — Security baseline and Private Vulnerability Reporting

---

## License

This repository's code is distributed under the **[GNU Affero General Public License v3.0 (AGPL-3.0)](LICENSE)** as an **expedient, strict copyleft choice** made without presuming the original QKMJ author's wishes. Adopting AGPL-3.0 does **not** imply any form of authorization, consent, or alignment with the original author.
