# Proposal

## Why

`go-qkmj` 已完成台灣十六張麻將規則引擎、Actor 牌桌／大廳、SSH／Web／WSS Telnet 終端閘道、SQLite／rqlite HA 儲存與 Gemini AI 玩家等完整功能，但目前專案門面 `README.md` 僅有 2 行佔位文字，且缺乏玩家手冊、維運部署指南、系統架構文件、QKMJ 歷史脈絡與開源社群治理檔案（`CONTRIBUTING.md`、`SECURITY.md`、`CODE_OF_CONDUCT.md`、GitHub Issue／PR 範本）。作為正式對外公開的 AGPL-3.0 開源專案，需要建立涵蓋「玩家、維運者、開發者與社群貢獻者」各個面向的完整文件體系，讓外部使用者能快速上手、部署與參與貢獻。

## What Changes

- **以《QKMJ 發展史》六大核心論點為全套文件之唯一敘事錨點（不得偏移）**：
  - `docs/history.md` 100% 純粹收錄《QKMJ 發展史：從開創先河的文字牌桌到跨越三十年的回望》定稿全文——不附加 `go-qkmj` 自我介紹、不點名任何三十年後之具體後繼專案或維護者、不替原作者 `sywu`（吳先祐）代言。
  - 全套其餘文件（`README.md`、`README.en.md`、`docs/*`、`CONTRIBUTING.md`、`SECURITY.md`）皆嚴格遵守六大核心論點：回到 1994 年現場肯定其開創先河定位（以「時代取捨 → 現代環境演進」取代事後貶抑）、以「作者創造、社群維繫、功能迭代」為主軸、映照系統與編碼世代演變、明確定位 `go-qkmj` 為仰賴人工智慧力量期望 100% 還原原創性之 Remake 作品且未獲原作者授權或背書、以歷史視角說明開源接力之必然，並在 AI 時代回望中凸顯人類原創與品味之無可取代。
- **專案門面與快速開始（正體中文主體 + 英文國際入口）**：
  - 全面重寫 `README.md`（正體中文）：開場致敬 1994 年交大原創、醒目連結導讀 `docs/history.md` 並附上 Remake 定位與非原作者授權聲明，接續介紹核心特色、架構總覽（Mermaid）、快速啟動（本機 TUI、SSH、Web 瀏覽器、WSS Telnet BBS 客戶端、Docker Compose）、文件導覽索引與 AGPL-3.0 授權。
  - 新增精簡英文入口 `README.en.md`：提供國際開發者與玩家快速理解 1994 QKMJ 歷史定位、AI 輔助 Remake 定位與非授權聲明、專案亮點、Quick Start 與正體中文文件（含 `docs/history.md`）導覽。
- **玩家手冊（`docs/player-guide.md`）**：
  - 完整連線教學：SSH（含鍵盤／寬度建議）、瀏覽器 Web 終端、以及台灣 BBS WSS Telnet 客戶端（Waterball、PttChrome、PCMan）自動寬框 16 色相容說明。
  - 台灣十六張麻將規則與台數對照（含底台、連莊拉莊、花牌、門清自摸、搶槓、天聽／地聽／咪幾、過水規則、五級卡片與四圈統計等，對齊 `internal/rules`、`openspec/specs/rules/` 並呼應經典 QKMJ 玩法傳統）。
  - 帳號註冊／登入、大廳與牌桌斜線指令、鍵盤快捷鍵與顯示／色階／字元寬度偏好設定。
- **維運與部署指南（`docs/deployment.md`）**：
  - 完整 CLI 旗標與環境變數對照表（對齊 `cmd/qkmj/main.go` 實際預設值與範圍限制）。
  - Docker 與 `compose.yaml` 單節點及 3 節點 `rqlite` Raft HA 部署流程（從早期校園單機與 port 7001／7002 分流演進至現代雲端水平擴展）、資料持久化與滾動升級說明。
  - 強制 TLS 憑證管理（自簽 SAN vs Let's Encrypt／PEM 檔案）、反向代理（Nginx／Caddy WebSocket 與 Subprotocol 轉發）、`/healthz` 健康檢查與連線限流。
  - Gemini AI 玩家設定（`GEMINI_API_KEY`、`gemini-decision-2` 決策模型、閒聊模型、逾時與人數上限）。
- **架構與開發者指南（`docs/architecture.md`）**：
  - 以「1994 時代取捨 → 現代雲端與 UTF-8 環境演進」視角對照（從校園主機輕量化桌長轉送演進至 Server-Side Actor 與 `Hidden Info Projection`、從 Big5／`TERM=vt100`／32-bit 相容層演進至原生 UTF-8 與純 VT100 逐列 diff 渲染器），搭配 Mermaid 圖表說明單向分層、`store` 語意原子邊界、AI 雙模型架構（並呼應 AI 時代與人類原創品味之分際）與 OpenSpec-Led Go TDD 流程。
- **參與說明與安全政策**：
  - 新增 `CONTRIBUTING.md`（不設固定表單或繁複規則，著重表達專案精神：呼應「藉回報越改越好」初衷、以 100% 還原原作品味為目標故無法無條件接受 PR 與 feature request、以及 AGPL-3.0 權宜嚴格授權之誠實立場）。
  - 新增 `SECURITY.md`（安全原則基線與 GitHub Private Vulnerability Reporting 漏洞通報流程）。
  - 考量本專案屬致敬原版之 Remake 性質，不建立 `CODE_OF_CONDUCT.md`、固定 Issue／PR 範本或制式社群規範。
- **輕量化視覺規範**：
  - 全面採用 Mermaid 圖表與結構化文字／表格，不將二進位 PNG 截圖放入 git 儲存庫以維持 repo 輕量。

## Capabilities

### New Capabilities

（無新增系統執行期 capability；本變更為純開源文件建置，已於 `.openspec.yaml` 宣告 `skip_specs: true`。）

### Modified Capabilities

（無既有執行期規格需求變更。）

## Impact

- **受影響檔案**：
  - 根目錄：`README.md`、`README.en.md`、`CONTRIBUTING.md`、`SECURITY.md`
  - `docs/`：`docs/history.md`、`docs/player-guide.md`、`docs/deployment.md`、`docs/architecture.md`
- **零程式碼破壞性**：不修改任何 Go 原始碼、`go.mod` 或執行期行為；所有文件內容均以現有程式碼與 `openspec/specs/` 為唯一事實來源（Single Source of Truth）。
