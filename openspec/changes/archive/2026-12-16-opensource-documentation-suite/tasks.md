# Tasks

## 1. 核心歷史錨點與專案門面

- [x] 1.1 新增 `docs/history.md`，100% 原文純粹收錄《QKMJ 發展史：從開創先河的文字牌桌到跨越三十年的回望》定稿全文（不附加 `go-qkmj` 自我介紹、不點名三十年後任何具體後繼專案或維護者，完整保留五章結構、歷史對照表、所有年代人物與結尾省思）。
- [x] 1.2 全面重寫 `README.md`（正體中文），頂部包含 6 枚品質徽章（`release.yml` CI 狀態、CI 強制覆蓋率門檻 `>= 90%`、Go Version、Go Report Card、Latest Release、AGPL-3.0 License），開場致敬 1994 年交大吳先祐原創定位、醒目連結 `docs/history.md` 並明確定位 `go-qkmj` 為仰賴人工智慧力量、期望 100% 還原原創性之 Remake 作品且未獲原作者授權或背書；涵蓋核心特色、系統架構 Mermaid 圖、快速啟動（本機 TUI／SSH／Web 瀏覽器／WSS Telnet BBS 客戶端／Docker Compose）、完整文件導覽連結與 AGPL-3.0 授權聲明，並核對所有指令與預設埠號（`:2222`、`:8443`、`:8081`）與 `cmd/qkmj/main.go`、`compose.yaml` 一致。
- [x] 1.3 新增精簡英文入口 `README.en.md`，頂部配置相同 6 枚品質徽章，摘要 1994 QKMJ 開創背景、AI 輔助 Remake 定位與非授權聲明、核心亮點、Quick Start 與正體中文文件導覽（含 `docs/history.md` 連結），並於 `README.md` 與 `README.en.md` 頂部建立雙向語言切換連結。

## 2. 分眾技術文件（`docs/`）

- [x] 2.1 核對 `internal/rules/`、`internal/lobby/`、`internal/tui/` 與 `openspec/specs/`，撰寫 `docs/player-guide.md`：涵蓋 SSH、瀏覽器 Web 終端與台灣 BBS WSS Telnet 客戶端（Waterball／PttChrome／PCMan）連線教學、台灣十六張麻將規則與台數一覽（呼應經典五級卡片、立直與四圈統計脈絡）、大廳／牌桌指令、快捷鍵與顯示／色階／字元寬度設定。
- [x] 2.2 核對 `cmd/qkmj/main.go`、`Dockerfile`、`compose.yaml` 與 `internal/bot/`，撰寫 `docs/deployment.md`：涵蓋完整 CLI 旗標與環境變數表格、SQLite 本機部署、Docker 與 3 節點 `rqlite` Raft HA 部署（從早期單機與分流演進至現代水平擴展）、強制 TLS 憑證與反向代理（WebSocket／Subprotocol 轉發）、`/healthz` 監控與 Gemini AI 玩家設定。
- [x] 2.3 核對 `AGENTS.md`、`internal/` 與 `openspec/specs/architecture/`，撰寫 `docs/architecture.md`：以「1994 時代取捨 → 現代雲端與 UTF-8 環境演進」視角（不事後貶抑原創架構），搭配 Mermaid 圖表說明單向分層架構、單一擁有者 Actor 模型、公平性與隱藏資訊隔離、純 VT100 逐列 diff 渲染器、AI 雙模型決策／閒聊管線（呼應人類原創與 AI 工具分際）、儲存原子邊界與 OpenSpec-Led Go TDD 開發流程。

## 3. 參與精神與安全政策

- [x] 3.1 新增 `CONTRIBUTING.md`（淡化具體條文準則，著重表達專案精神：呼應「藉由不斷的 bug report 使得程式愈來愈好」初衷、100% 還原原作品味之收件界線、不設形式門檻與 AGPL-3.0 權宜嚴格授權立場）與 `SECURITY.md`（安全基線、隱藏資訊隔離與 GitHub Private Vulnerability Reporting 通報流程）。

## 4. 跨文件一致性與 Pre-Archive 驗證

- [x] 4.1 驗證所有新增與修改 Markdown 文件內的相對連結皆指向存在檔案、Mermaid 區塊語法正確、無新增二進位截圖檔案於儲存庫，並逐一核對六大核心論點（特別是 `docs/history.md` 純粹原文、`README.md` 連結 `docs/history.md` 與 AI 輔助 Remake 定位及非授權聲明、零貶抑原創語氣、零點名後繼專案）。
- [x] 4.2 執行 `make check`、`GOWORK=off make check` 確認零迴歸，並對完整 `git diff` 執行 `code-review-and-quality` 五軸審查（著重文件正確性、可讀性、架構一致性與安全無敏感資訊外洩）。

## Workflow follow-up

- 審查通過後執行 `openspec archive opensource-documentation-suite --yes` 封存變更，提交並推送至遠端。
