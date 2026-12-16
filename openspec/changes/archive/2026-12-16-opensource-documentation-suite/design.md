# Design

## Context

`go-qkmj` 目前僅有 2 行佔位 `README.md` 與 `LICENSE`（AGPL-3.0），其餘完整技術規格散佈於 `openspec/specs/`、`AGENTS.md`、`cmd/qkmj/main.go` 與 `compose.yaml` 中（動機見 `proposal.md - Why`）。外部玩家、系統維運者與潛在貢獻者需要清楚的分眾入口與開源治理文件，且不得引入過大二進位素材或與實作脫節的臆測說明。

## Goals / Non-Goals

**Goals:**
- 建立依受眾分層（一般玩家、維運人員、開發者／貢獻者、歷史讀者）的完整開源文件地圖，避免單一 `README.md` 過度膨脹。
- 以正體中文為全站主體語言，並提供精簡英文版 `README.en.md` 作為國際開源社群入口。
- 所有技術參數（CLI 旗標、環境變數預設值、埠號、指令名稱、台數規則、依賴版本）均直接核對程式碼與 `openspec/specs/`，確保零過時或臆測內容。
- 全數採用 Mermaid 圖表與純文字／Markdown 表格，保持儲存庫輕量無二進位截圖。

**Non-Goals:**
- 本次不建立 `CHANGELOG.md`（依需求決議暫不納入）。
- 考量本專案為仰賴 AI 力量、以 100% 還原原作品味為目標之 Remake 作品，本次**不建立** `CODE_OF_CONDUCT.md`、固定格式的 GitHub Issue／PR 範本（`.github/ISSUE_TEMPLATE/`、`.github/PULL_REQUEST_TEMPLATE.md`）或制式社群治理規則。
- 本次不建立靜態網站生成器（如 Docusaurus／MkDocs／GitHub Pages）；所有 Markdown 文件以 GitHub 原生渲染（含 GitHub 原生 Mermaid 支援）為目標。
- 本次不修改任何 Go 原始碼、`go.mod`、`Dockerfile` 或 `compose.yaml`。

## Decisions

### 1. 文件資訊架構與檔案配置

```text
.
├── README.md                              # 正體中文主門面（1994 原創致敬、特色、快速開始、架構摘要、授權）
├── README.en.md                           # 精簡英文國際入口（1994 QKMJ 背景、Quick Start、文件連結）
├── CONTRIBUTING.md                        # 參與與回饋（著重專案精神、100% 原味還原邊界與 AGPL-3.0 說明）
├── SECURITY.md                            # 安全政策與 GitHub Private Vulnerability Reporting 流程
└── docs/
    ├── history.md                         # 《QKMJ 發展史》全文定稿（全套文件之核心敘事錨點）
    ├── player-guide.md                    # 玩家手冊（SSH/Web/WSS Telnet 連線、規則與台數、指令、顯示設定）
    ├── deployment.md                      # 維運與部署指南（旗標／環境變數、Docker/Compose、rqlite HA、TLS、Gemini AI）
    └── architecture.md                    # 架構與開發者指南（歷史痛點對照、分層、Actor、公平性隔離、VT100 渲染、AI 雙模型）
```

- **替代方案**：將所有說明塞進單一超長 `README.md` → **不採用**，因為玩家、維運者與開發者關注點差異極大，拆分為 `docs/` 專責文件可降低閱讀負擔並利於日後維護。

### 2. 語言、六大核心敘事準則與視覺策略

- **六大核心敘事準則（全套文件必須遵守，不得偏移）**：
  1. **回到 1994 年的歷史現場，確立「開創先河」的定位**：絕不以事後眼光貶抑 1994 年作品為「簡陋草創」，而是肯定其在台灣網路黎明期從零打造全螢幕彩色互動牌桌與輕量化分散架構的破格意義；其餘文件論及架構演進時，一律以「1994 時代取捨 → 現代環境演進」敘事。
  2. **以「作者創造、社群維繫、功能迭代」為敘事主軸**：透過技術取捨、社群高頻互動與規則折衷呈現軟體如何由作者與社群共同塑形。
  3. **借系統與環境的演變，映照軟體的衰老與退場**：對照 `a.out → ELF → amd64 → Big5/UTF-8` 的世代更迭，說明現代原生 UTF-8、靜態編譯與跨端點設計之意義。
  4. **尊重原作者界線，不替 `sywu` 代言，也不點名後繼專案**：`docs/history.md` 100% 純粹保留原文（不附加 `go-qkmj` 自我介紹、不點名三十年後任何具體後繼專案或維護者）；`README.md` 與 `README.en.md` 醒目連結 `docs/history.md` 並明確定位 `go-qkmj` 為仰賴人工智慧力量、期望 100% 還原 QKMJ 原創性之 Remake 作品，與原作者無關亦未獲其授權或背書。
  5. **以歷史視角理解「開源」作為三十年後延續的唯一解**：不把現代開源文化強加於 1994 年，並明確說明 AGPL-3.0 僅是在不擅自推測原作者意願下採取的權宜嚴格授權（不可推論此方式符合任何形式的原作者授權）；同時因專案以 100% 還原原作品味為目標，`CONTRIBUTING.md` 明確說明無法無條件接受所有 PR 與 feature request。
  6. **從 AI 時代回望，凸顯唯有屬於人類的原創與品味**：在介紹 `go-qkmj` 的現代重構與 Gemini AI 玩家時保持謙遜——AI 降低了跨平台重寫與陪打門檻，但 80×24 牌桌構圖巧思、節奏與規則直覺始終屬於人類原創。
- **語言**：主體（`README.md`、`docs/*`、`CONTRIBUTING.md`、`SECURITY.md`）全採正體中文（符合 `AGENTS.md` 語言政策與台灣十六張麻將目標社群）；另於根目錄提供精簡英文版 `README.en.md`，並在兩者頂部互放語言切換連結。
- **品質徽章（Badges）**：於 `README.md` 與 `README.en.md` 頂部提供 6 枚開源品質徽章（維持純文件變更、不更動 `.github/workflows/`）：
  - **CI & Release**（指向 `release.yml?branch=main`，涵蓋 `main` 推送時由 `ci.yml` 執行之 fmt／vet／golangci-lint／race tests／govulncheck／static build 與容器驗證）
  - **Coverage Gate**（Shields.io 顯示 CI 強制門檻 `>= 90%`，連結至 `.github/workflows/ci.yml`）
  - **Go Version**（Shields.io 自動讀取 `go.mod`）
  - **Go Report Card**
  - **Latest Release**（Shields.io 讀取 GitHub Releases）
  - **License: AGPL-3.0**（連結至 `LICENSE`）
- **視覺**：僅使用 GitHub 原生支援的 Mermaid 圖表（`flowchart`、`sequenceDiagram`）與 Markdown 表格，不納入 PNG 截圖於 git，維持儲存庫輕量且易於隨版本演進更新。

### 3. 事實核對來源（Single Source of Truth）

實作每份文件時必須直接讀取以下專案檔案核對細節，禁止憑記憶填寫：
- **CLI 旗標與環境變數**：`cmd/qkmj/main.go`、`compose.yaml`、`Dockerfile`
- **十六張麻將規則與台數**：`internal/rules/` 與 `openspec/specs/rules/`
- **大廳／牌桌指令與快捷鍵**：`internal/lobby/`、`internal/tui/` 與 `openspec/specs/lobby/`、`openspec/specs/tui/`
- **Web / WSS Telnet / SSH 連線細節**：`internal/adapter/web/`、`internal/adapter/ssh/`、`openspec/specs/adapter/`
- **AI Bot 模型與人設**：`internal/bot/`、`openspec/specs/bot/ai-player/spec.md`
- **開發／驗證命令與授權**：`Makefile`、`AGENTS.md`、`LICENSE`（AGPL-3.0）

### 4. 安全通報與歷史文件純粹性邊界

- **`SECURITY.md`**：採用 GitHub Private Vulnerability Reporting（`https://github.com/gjchentw/go-qkmj/security/advisories/new`），避免在公開 git 歷史暴露個人信箱，同時記錄專案安全基線（Argon2id、參數化查詢、強制 TLS、伺服器端隱藏資訊隔離）。
- **`docs/history.md`**：100% 原文純粹呈現《QKMJ 發展史：從開創先河的文字牌桌到跨越三十年的回望》定稿全文——不增刪段落、不附加 `go-qkmj` 廣告或自我介紹、不點名任何具體後繼專案。`README.md` 與 `README.en.md` 負責提供清楚的連結入口、Remake 定位與非原作者授權聲明。

## Risks / Trade-offs

- **[風險] 文件參數與程式碼逐漸脫節** → **緩解**：於實作階段逐一比對 `cmd/qkmj/main.go`、`Makefile` 與 `openspec/specs/`，並於 `CONTRIBUTING.md` 明確標註工程品質閘門。
- **[風險] 相對連結或 Mermaid 語法在 GitHub 渲染錯誤** → **緩解**：所有內部連結使用標準相對路徑並於驗證階段以腳本檢查檔案存在性；所有 Mermaid 標籤若含括號或特殊字元一律加上雙引號（例如 `id["Label (Detail)"]`），且僅使用 GitHub 完整支援之 `flowchart` / `sequenceDiagram`。
