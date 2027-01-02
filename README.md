# go-qkmj

**正體中文** | [English](README.en.md)

[![CI & Release](https://github.com/gjchentw/go-qkmj/actions/workflows/release.yml/badge.svg?branch=main)](https://github.com/gjchentw/go-qkmj/actions/workflows/release.yml)
[![Coverage Gate](https://img.shields.io/badge/coverage-%E2%89%A590%25%20(CI%20enforced)-brightgreen)](.github/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/gjchentw/go-qkmj)](go.mod)
[![Go Report Card](https://goreportcard.com/badge/github.com/gjchentw/go-qkmj)](https://goreportcard.com/report/github.com/gjchentw/go-qkmj)
[![Latest Release](https://img.shields.io/github/v/release/gjchentw/go-qkmj?display_name=tag)](https://github.com/gjchentw/go-qkmj/releases)
[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL%20v3-blue.svg)](LICENSE)

> **致敬 1994 年台灣網路黎明期的文字牌桌先河——以現代 Go 語言重新演繹台灣十六張麻將伺服器。**
>
> 📖 完整歷史脈絡請閱讀：**[《QKMJ 發展史：從開創先河的文字牌桌到跨越三十年的回望》](docs/history.md)**

---

## 緣起與聲明

1994 年 11 月中旬，交通大學資訊工程系學生吳先祐（`sywu`／`candle`）在 HiNet 尚未對大眾開放、校園仍以文字捲動 MUD 為主的年代，從零寫出全螢幕彩色互動的台灣十六張麻將 **QKMJ（網路休閒麻將）**，開創了華文圈即時視覺化棋牌連線遊戲的先河。

當年的交大工作站、a.out 執行檔與 Big5 終端已隨作業系統與硬體換代走入歷史。**`go-qkmj`** 是一部仰賴現代人工智慧力量以 Go 語言打造的 **QKMJ Remake 作品**——期望在現代 UTF-8 終端、SSH、瀏覽器與台灣 BBS WSS 客戶端上，盡可能 **100% 還原當年 QKMJ 的原創體驗與設計品味**，並透過開放原始碼與社群接力，讓這張經典 80×24 文字牌桌得以持續被遊玩、檢驗與修補。

> [!IMPORTANT]
> **非原作者授權聲明**：`go-qkmj` 為向經典致敬之開源 Remake 作品，與原版 QKMJ 作者吳先祐（`sywu`）無關，亦未獲得原作者的正式授權或背書。我們尊重原作者界線，不替原作者代言；相關歷史考據與時代省思請見 [docs/history.md](docs/history.md)。

---

## 核心特色

- **完整台灣十六張麻將規則引擎（`internal/rules`）**
  - 純函式與純狀態機設計：支援花牌補花、吃／碰／明暗加槓／搶槓、過水規則、立直（聽牌）、天聽／地聽／人胡、七搶一／八仙過海、一炮多響、四風連和、四圈統計、連莊拉莊與經典五級 VIP 卡片制度（錫／鐵／銅／銀／金卡）。
- **單一擁有者 Actor 架構與公平性隔離（`internal/table`、`internal/lobby`）**
  - 牌局邏輯與狀態集中於伺服器端牌桌 Actor；牌牆順序、對手手牌、暗槓牌面與他家吃碰選項皆經嚴格視角過濾（Hidden Info Projection），確保任何用戶端（含桌長與 AI 玩家）均無法窺探隱藏資訊。
- **原生 UTF-8 與多端點零安裝暢玩（`internal/tui`、`internal/adapter/`）**
  - **SSH 終端**（預設 `:2222`，`charm.land/wish/v2`）：任一現代終端機直接 `ssh` 上桌。
  - **Web 瀏覽器終端**（預設 `:8443`，強制 TLS HTTPS/WSS）：內建全螢幕 xterm.js 終端，免裝任何客戶端。
  - **台灣 BBS WSS Telnet 客戶端相容**：針對 `Sec-WebSocket-Protocol: telnet`（如 Waterball、PttChrome、PCMan）自動切換為鎖定 `GlyphModeWide` + 16 色標準 ANSI 與純 VT100 逐列 diff 渲染，完整對齊 80×24 框線、牌背與硬體游標。
  - **本機單人體驗（`--local-tui`）**：無需架站即可在終端機直接開桌與 AI 對打。
- **現代儲存與水平擴展（`internal/store`）**
  - 本機與測試使用純 Go SQLite（`modernc.org/sqlite`，零 CGO 依賴）；生產環境可切換至 1 至 3 節點 `rqlite` Raft HA 叢集，搭配獨立節點水平擴展與語意原子結算交易。
- **選配 Gemini AI 陪打與情境閒聊（`internal/bot`）**
  - 內建 10 位具不同人設之 AI 玩家（`QKMJ0`–`QKMJ9`，支援站長以 `--bot-personas-file` 外部 YAML／JSON 熱重載自訂人設，詳見 [docs/bot-personas.md](docs/bot-personas.md)），以 `gemini-decision-2` 進行單次多題共享輸入決策、以 `gemini-3.8-flash` 依進張與吃碰心情波動產生牌桌閒聊；AI 與人類共用完全相同的 `Player` 介面，絕不作弊。未設定 `GEMINI_API_KEY` 時自動安全停用。
- **安全與可驗證品質**
  - 密碼採 `Argon2id`（OWASP 記憶體硬化參數與常數時間比對）、全參數化 SQL、強制 TLS Web 閘道，並以 CI 強制執行 `fmt-check`、`go vet`、`golangci-lint`、`-race` 測試、`govulncheck` 與 `>= 90%` 覆蓋率門檻。

---

## 系統架構總覽

```mermaid
flowchart LR
    subgraph Clients["玩家端點"]
        SSHClient["SSH 終端<br/>(:2222)"]
        Browser["瀏覽器 xterm.js<br/>(HTTPS/WSS :8443)"]
        BBSClient["BBS WSS Telnet 客戶端<br/>(Waterball / PttChrome)"]
        LocalTTY["本機終端<br/>(--local-tui)"]
    end

    subgraph Adapters["終端適配層 (internal/adapter)"]
        SSHGW["SSH Gateway<br/>(wish/v2)"]
        WebGW["Web Gateway<br/>(gin + go-kittyd)<br/>Subprotocol 分流 & VT100"]
    end

    subgraph Core["核心層"]
        TUI["Server-Side TUI<br/>(internal/tui · bubbletea/v2)"]
        Lobby["Lobby Actor<br/>(internal/lobby)"]
        Table["Table Actor<br/>(internal/table)<br/>Hidden Info Projection"]
        Rules["純規則引擎 FSM<br/>(internal/rules)"]
        Bot["Gemini AI Bots<br/>(internal/bot)"]
    end

    subgraph Persistence["語意原子儲存 (internal/store)"]
        SQLite["SQLite (本機)"]
        Rqlite["rqlite Raft HA (叢集)"]
    end

    SSHClient --> SSHGW --> TUI
    Browser --> WebGW --> TUI
    BBSClient --> WebGW
    LocalTTY --> TUI

    TUI --> Lobby
    Lobby --> Table
    Table --> Rules
    Bot -->|"相同 Player 介面"| Table
    Lobby --> SQLite
    Lobby --> Rqlite
```

更深入的架構與歷史演進對照請見 [docs/architecture.md](docs/architecture.md)。

---

## 公開站台（立即試玩）

目前對外開放的 `go-qkmj` 站台如下（完整清單請見 [docs/sites.md](docs/sites.md)）：

| 站台 | 瀏覽器（HTTPS） | BBS WSS（Telnet） | SSH 終端 |
|---|---|---|---|
| **qkmj.win** | <https://qkmj.win/> | `wss://qkmj.win` | `ssh go.qkmj.win` |

---

## 快速開始

### 1. 本機直接編譯與試玩（需求：Go 1.27+）

```bash
# 取得原始碼並啟動伺服器（預設同時開啟 SSH :2222、HTTPS/WSS :8443、Health :8081，使用本機 SQLite qkmj.db）
go run ./cmd/qkmj
```

只想在本機終端直接開打（不開啟網路閘道）：

```bash
go run ./cmd/qkmj --local-tui
```

### 2. 連線方式

| 方式 | 指令／網址 | 備註 |
|---|---|---|
| **SSH 終端** | `ssh -p 2222 localhost` | 任意帳號皆可直接連線並於 TUI 內註冊／登入 |
| **瀏覽器 Web 終端** | `https://localhost:8443/` | 首次未指定憑證時自動產生自簽 ECDSA P-256 憑證 |
| **BBS WSS Telnet 客戶端** | `wss://localhost:8443/ws`（Subprotocol: `telnet`） | 自動啟用 `GlyphModeWide` + 16 色 + 純 VT100 逐列渲染 |
| **健康檢查** | `curl http://localhost:8081/healthz` | 回傳節點名稱、版本、儲存驅動與 AI 狀態 JSON |

### 3. Docker Compose 快速部署

```bash
# （選用）複製並自訂環境變數範本
cp .env.example .env

# 預設單節點：rqlite 10.10.2 + go-qkmj:edge（SSH :2222、HTTPS/WSS :8443、Health :8081）
docker compose up -d

# 選用監控：同時啟動 Grafana Alloy 推送指標至 Grafana Cloud（需於 .env 設定憑證）
docker compose --profile monitoring up -d
```

若要啟用 Gemini AI 玩家陪打，於 `.env` 取消註解並設定 `GEMINI_API_KEY` 即可（完整設定、固定版本切換與多節點擴展說明請見 [docs/deployment.md](docs/deployment.md)）。

---

## 文件導覽

| 文件 | 適合對象 | 內容摘要 |
|---|---|---|
| [docs/sites.md](docs/sites.md) | 玩家／站長 | 目前運行中之公開 `go-qkmj` 站台列表（HTTPS／WSS／SSH）與登錄說明 |
| [docs/history.md](docs/history.md) | 所有讀者 | 《QKMJ 發展史：從開創先河的文字牌桌到跨越三十年的回望》完整史料與時代省思 |
| [docs/player-guide.md](docs/player-guide.md) | 玩家 | SSH／Web／BBS 客戶端連線教學、十六張規則與台數、大廳與牌桌指令、快捷鍵與顯示設定 |
| [docs/deployment.md](docs/deployment.md) | 維運者 | 完整 CLI 旗標與環境變數、Docker／rqlite HA 部署、TLS 憑證與反向代理、Gemini AI 設定 |
| [docs/bot-personas.md](docs/bot-personas.md) | 站長／創作者 | 外部 YAML／JSON 自訂 10 位 AI 玩家人設、Docker 目錄掛載熱重載、排錯、避雷與創作範例 |
| [docs/architecture.md](docs/architecture.md) | 開發者 | 1994 時代取捨至現代架構演進、分層邊界、Actor 模型、公平性隔離、VT100 渲染與 TDD 流程 |
| [CONTRIBUTING.md](CONTRIBUTING.md) | 參與者 | 專案精神、原味還原邊界與自由回饋說明 |
| [SECURITY.md](SECURITY.md) | 安全研究者／維運者 | 安全設計基線與 GitHub Private Vulnerability Reporting 漏洞通報流程 |

---

## 授權與致敬

- 本專案之程式碼以 **[GNU Affero General Public License v3.0 (AGPL-3.0)](LICENSE)** 釋出。此授權係在不擅自推測原版作者意願下所採取的**權宜嚴格授權**，藉以防止作品遭封閉挪用；**不得據此推論此方式符合或代表原版作者任何形式的授權或同意**。
- 謹向 1994 年在交通大學資訊工程系從零開創 QKMJ 的吳先祐（`sywu`／`candle`），以及三十年來在 `tw.bbs.rec.mj`、全台校園 BBS 站與 FreeBSD ports 接力維繫這張文字牌桌的所有前輩致敬。技術可隨時代演進重寫，但 1994 年那份在 80×24 文字螢幕裡凝縮整張台灣麻將牌桌的原創與品味，始終無可取代。
