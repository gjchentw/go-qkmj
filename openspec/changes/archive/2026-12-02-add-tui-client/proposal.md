# Proposal: add-tui-client

## Why

`go-qkmj` 的後端五層核心（`internal/rules`、`internal/store`、`internal/table`、`internal/bot`、`internal/lobby`）皆已完成且達成 90%+ 測試覆蓋與單向依賴邊界驗證。接下來需要實作呈現層 `internal/tui`，為未來的 SSH（`wish/v2`）與 Web（`go-kittyd` + `xterm.js`）雙入口提供統一、可測試、零亂碼、100% 保留經典 QKMJ 80×24 牌桌體驗與肌肉記憶的 Server-Side TUI。

同時，為確保開發者與玩家在 SSH／Web 閘道上線前即可直接於本機終端實測完整畫面、排版、中文字寬對齊與完整對局手感，本提案亦在 `cmd/qkmj` 加入 `--local-tui` 本機試玩模式，串接真實 SQLite、`Lobby`、`Table` 與 AI（未設 `GEMINI_API_KEY` 時自動掛載內建 Heuristic AI），完整走過登入問答、大廳開桌、`/ai` 召喚與實戰結算流程。

## What Changes

1. **導入 Charm v2 TUI 相依（僅供 `internal/tui` 與 `cmd/qkmj` 使用，核心五層零汙染）**：
   - 新增 `charm.land/bubbletea/v2`、`charm.land/lipgloss/v2`（並依需要引入顯示寬度工具），核心五層（`rules`/`store`/`table`/`bot`/`lobby`）仍由 `cmd/qkmj/arch_test.go` 強制保證零框架匯入。
2. **新增 `internal/tui` 套件，實作三大 Capability Domain**：
   - **`tui/tile-rendering`**：原生 UTF-8 全形兩字文字牌（萬／索／筒／風／三元／花牌）、直式（2×2）與橫式（4×1）牌面與牌背、五類花色預設配色與自訂覆寫、4 階色彩能力降級（無色／`NO_COLOR`、16 色、256 色、TrueColor），以及 `Narrow UTF-8`（預設，2 個 1-col 符號精準填滿每個 2 欄邏輯格且所有轉角無縫銜接）、`Wide CJK` 與 `Pure ASCII` 三種字元集。
   - **`tui/table-canvas`**：純函式確定性 `80×24` Cell-Buffer 畫布（`[24][80]Cell`），完整重現經典 QKMJ 大廳畫面（含 Node Name 分隔線嵌標與捲動訊息區）與打牌畫面六大區域（自己永遠在下方、四家手牌／牌組／花牌、4×17 共用牌河、資訊欄、玩家名單與莊家反白、動作選擇列與多型右側子框、方位羅盤與四家思考計時、對話區與輸入列），並支援胡牌台型、金額統計、海底流局、吃法／多槓／立直棄牌選單與大廳公告分頁等疊加畫面；大於 80×24 時以統一偏移量置中／定位、小於 80×24 時顯示尺寸不足提示而不毀損狀態。
   - **`tui/shell-and-inputs`**：基於 `bubbletea/v2` Elm Architecture 的非同步單一會話狀態機（`WaitName` → `WaitPassword`/`WaitNewUser` → `WaitKillDup` → `Lobby` → `AtTable` → `Playing`），實作五種單一焦點輸入模式（`Talk`/`Play`/`Action`/`Chow`/`Prompt`）、`TAB` 記憶切換與「打字絕不搶焦點」、95p3+ 擴充自摸宣告（列 15–17 子框 `5聽 6九` 與多槓／立直選牌）、字素感知中文輸入列與 50+ 筆歷史、非凍結「按 Enter 繼續」局間節奏、反白高亮＋實體游標雙重選牌指示、預設關閉滑鼠攔截以保留終端原生選字複製，以及全狀態 `Ctrl-L` 完整重繪與 `Ctrl-C` 乾淨離線。
3. **小幅擴充 `internal/lobby` 偏好讀取支援**：
   - 在 `lobby.AuthOutcome` 補上已於登入載入的 `Preferences UserPreferences`（零額外 DB 查詢）並提供 `Lobby.SessionPreferences(ctx, sessionID)`，讓 `internal/tui` 透過 `internal/lobby` 取得玩家個人配色／顯示／提示音／功能鍵設定，維持不直接匯入 `internal/store` 的架構鐵律。
4. **新增 `cmd/qkmj --local-tui` 本機實戰試玩入口**：
   - 在 `cmd/qkmj` 新增 `--local-tui` 旗標，開啟本機 SQLite（預設記憶體或指定 DSN）、啟動 `Lobby` Actor 與 AI 池（有 `GEMINI_API_KEY` 用 Google AI，否則用內建 Heuristic AI），於目前終端執行 `bubbletea/v2` 完整登入、大廳與打牌流程，退出時嚴格執行優雅關機。

## Capabilities

### New Capabilities

- `tui/tile-rendering`: 原生 UTF-8 全形文字牌、直式／橫式牌面與牌背、三種字寬字元集（Narrow UTF-8 / Wide CJK / Pure ASCII）及四階色彩分層與無障礙配色契約。
- `tui/table-canvas`: 確定性 80×24 Cell-Buffer 畫布、大廳與打牌畫面六區精確座標渲染、多型右側子框、牌河／胡牌／金額統計／流局疊加層，以及尺寸調整與過小保護。
- `tui/shell-and-inputs`: 基於 `bubbletea/v2` 的登入問答與大廳／牌桌會話狀態機、五種單一焦點輸入模式、95p3+ 擴充宣告互動、字素編輯與輸入歷史、非凍結提示節奏與 `cmd/qkmj --local-tui` 整合。

### Modified Capabilities

- `lobby/lobby-actor`: `AuthOutcome` 補附已載入之 `UserPreferences` 並新增 `SessionPreferences` 唯讀查詢，使 `internal/tui` 無須匯入 `internal/store` 即可載入玩家偏好。

## Impact

- **受影響套件**：
  - 新增 `internal/tui/`（純函式畫布、字元集與配色、牌桌與大廳渲染器、輸入列編輯器、Bubble Tea v2 `Model`/`Update`/`View` 與完整單元／快照／端對端測試）。
  - 小幅更新 `internal/lobby/`（`AuthOutcome.Preferences` 與 `SessionPreferences`）。
  - 更新 `cmd/qkmj/main.go`（新增 `--local-tui` 模式與接線測試）。
  - 更新 `go.mod` / `go.sum`（僅引入 `charm.land/bubbletea/v2`、`charm.land/lipgloss/v2` 及其必要相依）。
- **架構不變量**：
  - `cmd/qkmj/arch_test.go` 自動驗證 `internal/tui` 僅匯入 `rules`/`table`/`lobby`（絕不匯入 `store`/`bot`/`adapter/*`），且核心五層絕不匯入 `bubbletea` 或 `lipgloss`。
  - 全專案維持 `make check`（`golangci-lint` 0 issues）、`make coverage-check` `>= 90.0%` 與 `GOWORK=off` 驗證通過。
