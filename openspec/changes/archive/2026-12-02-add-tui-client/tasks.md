# Tasks

## 1. 依賴導入、偏好介面擴充、字元集與 80×24 Cell-Buffer 畫布

- [x] 1.1 在 `go.mod` 導入 `charm.land/bubbletea/v2` 與 `charm.land/lipgloss/v2`，同步強化 `cmd/qkmj/arch_test.go`（核心五層禁止匯入 `charm.land/lipgloss`），並以 TDD 在 `internal/lobby` 擴充 `AuthOutcome.Preferences` 與 `Lobby.SessionPreferences(ctx, sessionID)`；驗證 `go test -race -count=1 ./...` 通過
- [x] 1.2 以 TDD 建立 `internal/tui/types.go`、`internal/tui/glyphs.go` 與 `internal/tui/glyphs_test.go`（34 張牌＋8 張花牌全形正體中文雙字定義、直／橫拆分、Narrow UTF-8 雙字配對／Wide CJK／Pure ASCII 三模式 `GlyphSet`、4 階 `ColorLevel` 含 `NO_COLOR` 與 `TileColorPrefs` 覆寫）；驗證 `go test -race -count=1 ./internal/tui` 通過
- [x] 1.3 以 TDD 建立 `internal/tui/canvas.go` 與 `internal/tui/canvas_test.go`（確定性 `[24][80]Cell` 畫布、雙寬字元覆寫自動清理半格、每列顯示寬度不變量、ANSI 與無色模式輸出、大於 80×24 偏移定位與小於 80×24 安全尺寸提示）；驗證 `go test -race -count=1 ./internal/tui` 通過

## 2. 字素輸入編輯器、大廳渲染與 80×24 牌桌完整渲染器

- [x] 2.1 以 TDD 建立 `internal/tui/editor.go`、`internal/tui/format.go`、`internal/tui/render_lobby.go` 及對應測試（字素／rune 單行輸入列編輯、顯示寬度上限 63/43、遮蔽密碼 `*`、50+ 筆輸入歷史、大廳 80×24 框架含第 22 列 `NodeName` 嵌標、自動換行捲動訊息區、全部大廳查詢事件格式化與公告分頁疊加）；驗證 `go test -race -count=1 ./internal/tui` 通過
- [x] 2.2 以 TDD 建立 `internal/tui/render_table.go` 與 `internal/tui/render_table_test.go`（打牌畫面六區精確座標、相對座位旋轉讓自己永遠在下方、四家手牌／牌組／暗槓加槓修正與花牌、4×17 共用牌河與無色模式交替粗體、資訊欄全形數字、玩家名單與莊家反白、動作選擇列與列 15–17 多型右側子框、方位羅盤與計時、胡牌兩欄台型／金額統計／海底流局疊加層，並以逐格座標斷言測試三種字寬與無色模式）；驗證 `go test -race -count=1 ./internal/tui` 通過

## 3. Bubble Tea v2 非同步會話狀態機與五模式輸入控制

- [x] 3.1 以 TDD 建立 `internal/tui/events.go`、`internal/tui/model.go`、`internal/tui/input.go` 與 `internal/tui/model_test.go`（登入問答 `WaitName`/`WaitPassword`/`WaitNewUser`/`WaitKillDup`、`/passwd` 非凍結遮蔽改密、`Lobby`/`AtTable`/`Playing` 切換、五種單一焦點輸入模式、`TAB` 記憶切換與打字不搶焦點、大小寫代號出牌、95p3+ `5聽`/`6九` 與多槓／立直子選單、胡牌→金額統計→流局按 Enter 繼續不凍結、`F1`–`F4` 快捷鍵、預設關閉滑鼠攔截、`Ctrl-L` 完整重繪與 `Ctrl-C` 乾淨離線）；驗證 `go test -race -count=1 ./...` 通過

## 4. 真實後端端對端對局測試、`cmd/qkmj --local-tui` 整合與完整品質閘門

- [x] 4.1 以 TDD 在 `internal/tui/e2e_test.go` 建立真實 `Lobby` + `Table` + Heuristic AI 端對端對局測試（登入 → 開桌 → 召喚 3 AI → 完整打到流局／胡牌結算與按 Enter 進下一局），並在 `cmd/qkmj/main.go` 與 `cmd/qkmj/main_test.go` 實作 `--local-tui` 本機試玩模式（未設 `GEMINI_API_KEY` 自動掛載 Heuristic AI、退出依序關閉 `Lobby` → `Store`）；驗證 `go test -race -count=1 ./...` 通過
- [x] 4.2 執行完整預封存品質閘門（`make check`、`make coverage-check` `>= 90.0%`、`GOWORK=off make check`、`GOWORK=off make coverage-check`、`openspec validate add-tui-client`）與 5-axes 審查（Correctness / Readability / Architecture / Security / Performance），修畢所有阻斷項目後回報
- [x] 4.3 以 TDD 修正宣告視窗結束與局末疊加層之殘留反白（狀態機 `clearActionPrompts` 歸位 `InputModeAction`/`InputModeChow` 與 `savedGameMode` 至 `InputModePlay` 且不搶 `InputModeTalk`/`InputModePrompt`、`TileDrawnPublicEvent` 清除過期宣告提示；渲染層 `renderActionBar` 與 `renderSelfSeat` 守衛 `act.Active` 與 `Overlay == OverlayNone`），補齊單元測試並重跑雙模式 `make check`、`make coverage-check` 與實機截圖驗證

## Workflow follow-up

- 完成實作、驗證與 5-axes 審查後，同步至 `openspec/specs/tui/tile-rendering/spec.md`、`openspec/specs/tui/table-canvas/spec.md`、`openspec/specs/tui/shell-and-inputs/spec.md` 與 `openspec/specs/lobby/lobby-actor/spec.md`，並封存 `add-tui-client`。
