# Design: add-tui-client

## Context

`go-qkmj` 的後端五層核心已完成（`internal/rules`、`internal/store`、`internal/table`、`internal/bot`、`internal/lobby`），所有業務邏輯與隱藏資訊隔離皆由 Single-Owner Actor 負責。呈現層 `internal/tui` 須在純文字終端上完整還原經典 QKMJ 80×24 牌桌體驗與五種輸入模式肌肉記憶，同時作為未來 SSH（`wish/v2`）與 Web（`go-kittyd` + `xterm.js`）共用的同進程 Server-Side TUI 程式。

歷史經驗顯示，將原版 `qkmj.c`/`screen.c`/`input.c` 直接搬到 Go TUI 時最常見四大致命失敗點：
1. 以流式排版盒模型（`JoinHorizontal`/`JoinVertical`）硬拚 80×24 牌桌，導致 1 格偏移即全盤跑版且難以處理疊加視窗；
2. 沿用 CP950 2-byte 假設或將 Unicode Ambiguous 框線（`│ ─ ┌ ┐ ├ ┤ ┼ □ ▉ ▇`）誤判為 2 欄，導致現代 UTF-8 終端往左縮排；
3. 延續原版同步阻塞 `wait_a_key`／`ask_question` 與 curses 局部覆寫，導致等待期間網路凍結、重繪漏色；
4. 輸入焦點散落且以 byte 刪字切斷中文字。

本設計以 **Charm v2 (`bubbletea/v2` + `lipgloss/v2`) + 確定性 80×24 Cell-Buffer 畫布 + 純函式整幀重繪 + 非同步 Elm 狀態機** 系統性根除上述所有問題。

## Goals / Non-Goals

### Goals
- 嚴格遵守 `openspec/specs/architecture/spec.md` 單向分層：`internal/tui` 僅匯入 `internal/rules`、`internal/table`、`internal/lobby`（零 `internal/store`、零 `internal/bot`、零 `os/exec`），且核心五層不匯入 `bubbletea`/`lipgloss`。
- 以確定性 `[24][80]Cell` 畫布精準重現 `qkmj-ux/screen-matrix` 全部座標，預設採用 **Narrow UTF-8 雙字配對框線** 確保全球 SSH 與 `xterm.js` 零錯位，並支援 **Wide CJK**、**Pure ASCII** 與四階色彩降級（含 `NO_COLOR`）。
- 實作完整非同步會話狀態機（登入問答 → 大廳 → 等桌 → 打牌 → 結算確認）與五種單一焦點輸入模式、`TAB` 記憶、打字不搶焦點、95p3+ 擴充宣告（列 15–17 多型右側子框）、反白＋硬體游標雙重選牌指示，以及預設關閉滑鼠攔截。
- 提供 `cmd/qkmj --local-tui` 本機試玩入口，未設 `GEMINI_API_KEY` 時自動掛載內建 Heuristic AI `bot.Pool`，可立即開桌 `/ai` × 3 進行實戰驗收。
- 全域高可測試性：無須真實 TTY 即可驗證每格 `(row, col)` 內容、寬度、配色、鍵盤狀態轉移與完整對局流程，維持專案整體覆蓋率 `>= 90.0%`。

### Non-Goals
- 本次不實作 SSH 閘道（`internal/adapter/ssh`）與 Web 閘道（`internal/adapter/web`），僅確保 `internal/tui` 透過標準 `tea.Model` / `tea.Program` 介面可直接被兩者同進程掛載。
- 本次不引入 `bubbles/v2` 重量級元件（因 80×24 輸入列需要精確單行顯示寬度裁切、遮蔽密碼與歷史瀏覽，自寫 ~120 行純函式 rune/width 編輯器更精準可控且零額外相依）。
- 不實作滑鼠點擊攔截（保留終端原生選字複製體驗）。

## Technical Selection Record（依 `qkmj-ux/terminal-environment` 評估準則）

| 評估準則 | 選定方案：`charm.land/bubbletea/v2` (`v2.2.0`) + `charm.land/lipgloss/v2` (`v2.1.1`) + 自研 `80×24` Cell-Buffer `Canvas` | 理由與取捨 |
|---|---|---|
| **Unicode 寬度正確性** | 自研 `[24][80]Cell` 雙寬格線緩衝區 + `GlyphSet`（Narrow UTF-8 雙字配對／Wide CJK／Pure ASCII）+ 字素寬度計算（不以 byte length 算寬） | 比直接用 `lipgloss.JoinHorizontal` 精確 100 倍：每個雙欄邏輯格皆有寬度不變量檢查，並徹底解決 Ambiguous 框線在各終端寬度不一致的問題。 |
| **顏色分層** | `lipgloss/v2` 樣式搭配明確 4 階 `ColorLevel`（`none`/`16`/`256`/`truecolor`）＋ `NO_COLOR` 偵測；無色模式零 ANSI 色碼，僅輸出粗體／反白 | 與未來 `wish/v2` 及 `go-kittyd` 顯式色彩注入完美相容，且所有狀態皆有非色彩視覺區分。 |
| **按鍵處理** | `bubbletea/v2` `tea.KeyPressMsg` 統一解碼方向鍵、修飾鍵（`Ctrl-A/C/D/E/H/L/N/P/U`、`TAB`、`F1`–`F4`）、CR/LF 正規化與大小寫字母 | 免去自寫 terminfo / ANSI 逃脫碼解析器，天然支援現代鍵盤協定與 SSH／Web 雙入口。 |
| **輸入法組字（IME）** | `bubbletea/v2` 直接交付完整 UTF-8 字串（含中文字與貼上），搭配自研 rune/grapheme 單行輸入列編輯器 | 不切斷 UTF-8 byte，完全相容 macOS／Windows／Linux 與瀏覽器 xterm.js 中文輸入法。 |
| **視窗尺寸變更** | 訂閱 `tea.WindowSizeMsg`：`< 80×24` 顯示安全提示、`>= 80×24` 以統一 `(offsetX, offsetY)` 繪製並同步平移硬體 `tea.Cursor` | 無需手動重繪即可自適應縮放，也不會因暫時縮小丟失任何牌局狀態。 |
| **遠端遊玩與延遲** | 同進程 Server-Side TUI，每一連線獨立 `tea.Program`（`WithInput`/`WithOutput`/`WithContext`），與同進程 `Lobby`/`Table` 零網路跳數 | 未來接上 `wish/v2`（SSH）與 `go-kittyd`（WebSocket）完全共用同一套 `tui.Model`，無須 `os/exec`。 |
| **跨平台發佈** | 純 Go 零 CGO，相容 Linux／macOS／Windows 與現有 `goreleaser`/Docker 多架構映像 | 維持 `GOWORK=off` 獨立建置與零外部執行期相依。 |
| **自動化畫面測試** | `Canvas` 與 `Model.Update`/`RenderCanvas` 皆為確定性純函式，不需 PTY 即可在 `go test -race` 逐格斷言 `(row, col)` 字元、寬度與樣式 | 根治「TUI 只能肉眼測、改一點壞一片」的歷史痛點。 |

## Architecture & Module Decomposition

```text
internal/tui/
  types.go          # Option (WithVersion, WithColorLevel, WithGlyphMode, WithClock, WithLogger...), ColorLevel, GlyphMode, InputMode, ShellPhase, OverlayKind
  glyphs.go         # TileGlyph (34 tiles + 8 flowers), GlyphSet (Narrow UTF-8 / Wide CJK / Pure ASCII), ThemePalette (4-tier color + TileColorPrefs override), display-width helpers
  canvas.go         # Deterministic 80x24 Cell-Buffer ([24][80]Cell), WriteString/WriteRune/WriteWide/FillRect/StyleCell, RenderANSI(colorLevel, termW, termH)
  editor.go         # Grapheme/rune-aware single-line LineEditor (display-width cap 63/43, masked password mode, Ctrl-A/E/U/D/H, 50+ history)
  format.go         # Pure formatting helpers for Lobby events (/help, /player, /lurker, /table, /free, /who, /find, /stat, /blocks, welcome banner) + word-wrap by display width
  render_lobby.go   # Pure renderer: 80x24 Lobby frame, NodeName separator badge (row 22), scrolling message viewport (rows 0-21), input/prompt line (row 23), Pager overlay
  render_table.go   # Pure renderer: 80x24 Playing frame, 4 relative seats (self/right/top/left hands, melds, flowers), 4x17 river, info header, player list, action bar, polymorphic right sub-box, compass & thinking timers, Win/Settle/Draw overlays
  model.go          # Bubble Tea v2 Model: Init/Update/View, async Lobby/Table event subscriptions (tea.Cmd), 1s timer tick for active seat thinking time, graceful disconnect on Ctrl-C/quit
  input.go          # Key dispatcher following client-shell/spec.md flowchart: global keys (Ctrl-C/Ctrl-L), Prompt/WaitKey, ModeTalk (TAB, F1-F4, LineEditor), ModePlay (WaitDraw/WaitThrow), ModeAction (0-4 + 5聽/6九), ModeChow (chow/kong/riichi sub-choice)
  events.go         # Internal tea.Msg wrappers (lobbyEventMsg, tableEventMsg, authResultMsg, tickMsg) & Table/Lobby client port interfaces for clean DI testing
```

### 1. Narrow UTF-8 雙字配對字元表（零破角幾何證明）

在 `80×24` 矩陣中，所有原版框線皆位於偶數欄（`0, 10, 46, 56, 66, 76`）。預設 `Narrow UTF-8` 模式以「2 個 1-col Unicode 字元」對應原版 1 個 2-col 邏輯格，確保所有垂直線嚴格落在偶數欄、所有水平線連續無斷裂：

| 邏輯符號 | Narrow UTF-8（2 cols） | Wide CJK（1 char = 2 cols） | Pure ASCII（2 cols） |
|---|---|---|---|
| 橫線 `H` | `"──"` | `"─"` | `"--"` |
| 直線 `V` | `"│ "` | `"│"` | `"||"` |
| 左上角 `TL` | `"┌─"` | `"┌"` | `"++"` |
| 右上角 `TR` | `"┐ "` | `"┐"` | `"++"` |
| 左下角 `BL` | `"└─"` | `"└"` | `"++"` |
| 右下角 `BR` | `"┘ "` | `"┘"` | `"++"` |
| 左 T `LT` | `"├─"` | `"├"` | `"++"` |
| 右 T `RT` | `"┤ "` | `"┤"` | `"++"` |
| 十字 `Cross` | `"┼─"` | `"┼"` | `"++"` |
| 下 T `BT` | `"┴─"` | `"┴"` | `"++"` |
| 桌角 `Corner` | `"□ "` | `"□"` | `"[]"` |
| 直式牌背（每半格） | `"██"`（上下各一） | `"▉"`（上下各一） | `"##"`（上下各一） |
| 橫式牌背（4 cols） | `"████"` | `"▇▇"` | `"####"` |
| 系統符號 `◇` / `★` | `"◇ "` / `"★ "` | `"◇"` / `"★"` | `"<>"` / `"**"` |

驗證第 18 列分隔線（欄 0–77）：
- 欄 0–1：`├─`（垂直 `│` 在欄 0，水平 `─` 接往欄 2）
- 欄 2–55：27 組 `──`
- 欄 56–57：`┼─`（左側 `──` 接入欄 56 `┼`，垂直 `│` 貫穿欄 56，右側 `─` 接往欄 58）
- 欄 58–75：9 組 `──`
- 欄 76–77：`┤ `（左側 `──` 接入欄 76 `┤`，垂直 `│` 貫穿欄 76）
全列顯示寬度精確為 **78 欄**，所有轉角與十字交叉點 100% 密合！

### 2. 多型右側子框（列 15–17、欄 58–75）狀態設計

列 13–14 永遠固定顯示 `0  1  2  3  4` 與 `無 吃 碰 杠 胡`（`col = 60 + 3*i`）。列 15–17 依目前最高優先狀態繪製外框與內容：

1. **子選擇模式（`ModeChow` 或已記憶為 `ModeChow`）**：
   - 吃法選擇：`234 345`（第 `k` 項於 `(16, 61+4*k)`，游標停於 `(16, 61+4*k)` 並反白目前選中項）。
   - 多組可槓選牌（按 `3 杠` 後有 ≥2 張合法暗槓／加槓牌）：以編號列出（例如 `1一萬 2紅中`），按 `1`–`4` 或 `←`/`→` + `Enter` 送出對應 `ActionConcealedKong`/`ActionAddedKong`。
   - 多張立直棄牌選牌（按 `5 聽` 後有 ≥2 張合法立直棄牌）：以編號或手牌代號選擇並送出 `ActionDeclareRiichi{Tile}`。
2. **自摸擴充宣告提示（`ModeAction` 且 `CanRiichi || CanNineTerminals`）**：
   - 於列 16 顯示 `5聽` 與／或 `6九`（反白高亮可用項），按 `5` 直接宣告聽牌（若僅 1 張可棄牌直接送出，否則切入子選擇）或按 `6` 直接宣告 `ActionNineTerminals`。
3. **最近出牌提示（有最新公開出牌且尚未被下一位摸牌或自己宣告清除）**：
   - 顯示 `<玩|下|對|上>家打（<橫式牌面>）`。
4. **空白**：無上述任一狀態時留白。
5. **雙層防禦不變量（避免殘留反白與死焦點）**：
   - **狀態機層**：`clearActionPrompts()` 於清除 `actionOpts`/`pendingSelf`/`pendingClaim`/`subChoice` 時，若目前焦點或 `TAB` 記憶模式停在 `InputModeAction`/`InputModeChow`，立即歸位為 `InputModePlay`（絕不改動使用中的 `InputModeTalk` 或 `InputModePrompt`）；於 `MeldDeclaredEvent`、`HandSettledEvent`、`MatchAbortedEvent` 與 `TileDrawnPublicEvent` 皆統一走此歸位路徑。
   - **渲染層**：`renderActionBar` 與 `renderSelfSeat` 皆額外以 `state.Overlay == OverlayNone`（以及 `act.Active`）作為渲染守衛，使局末胡牌／金額統計／流局疊加層永遠不出現動作列數字或手牌選取殘留反白。

### 3. 非同步事件串流與生命週期（零阻塞、零洩漏）

- `internal/tui` 定義窄介面（`LobbyClient`），由 `*lobby.Lobby` 直接實作，方便單元測試注入替身或真實 `Lobby`。
- 登入成功取得 `*lobby.ClientSession` 後，`Update` 透過非阻塞 `tea.Cmd` 持續監聽 `<-sess.Events()`（每次收到一筆事件後自動回傳下一次 `waitLobbyEventCmd`）。
- 收到 `lobby.TableAttachedEvent` 後保存 `tableHandle` 與 `playerSess` 並啟動 `waitTableEventCmd(playerSess.Events())`；收到 `lobby.TableDetachedEvent` 或 `table.DissolvedEvent` 時清空牌桌參照並切回大廳畫面。
- 每張牌局進行中啟動 `1s` `tea.Tick` 更新目前輪到玩家的即時思考計時（加上自上次 `TurnChangedEvent` 經過的秒數，新局自動歸零）。
- 收到 `Ctrl-C` 或 `DisconnectedEvent` 時，透過短逾時 `context.WithTimeout` 呼叫 `Lobby.Disconnect`（若尚未離線）再回傳 `tea.Quit`，保證零 goroutine 洩漏。

### 4. `internal/lobby` 小幅偏好擴充與 `cmd/qkmj --local-tui`

- `internal/lobby/actor.go`：`loadDefaultNote` 改為 `loadPreferences(ctx, username) UserPreferences`（仍只呼叫一次 `AccountStore.GetPreferences`，零額外 DB 查詢），將其填入 `AuthOutcome.Preferences`，並新增 `Lobby.SessionPreferences(ctx, sessionID) (UserPreferences, error)` 供 TUI 隨時查詢（如 `/beep` 變更後同步）。
- `cmd/qkmj/main.go`：新增 `--local-tui` 旗標。啟動時開啟 SQLite、`Lobby` Actor 與 AI 池（若無 `GEMINI_API_KEY` 則改以 `bot.NewPool(identities, bot.NewHeuristicPolicy())` 建置本機 AI 池），以 `tea.NewProgram(tui.NewModel(lb, ...))` 執行本機互動終端（不啟動 HTTP 健康檢查伺服器以免佔埠干擾本機試玩），待 `Program.Run()` 結束後嚴格依序執行 `lb.Close()` → `st.Close()`。

## Risks / Trade-offs

- **Charm v2 API 差異**：`bubbletea/v2`（`v2.2.0`）的 `View()` 回傳 `tea.View` 結構（透過 `tea.NewView(content)`、`v.AltScreen = true`、`v.Cursor = tea.NewCursor(x, y)`）而非 v1 的 `string`，且按鍵事件為 `tea.KeyPressMsg`。將在 Task 1.1 引入相依後立即驗證實際簽章。
- **覆蓋率維持 `>= 90.0%`**：TUI 檔案行數較多，須確保 `glyphs.go`、`canvas.go`、`editor.go`、`render_lobby.go`、`render_table.go`、`model.go`、`input.go` 各有高覆蓋率的確定性單元與整合測試（涵蓋窄／寬／ASCII、無色／彩色、全部五模式與錯誤路徑），避免拉低整體覆蓋率。
- **架構邊界檢查**：需確認 `cmd/qkmj/arch_test.go` 對 `internal/tui` 的允許依賴表（`rules`/`table`/`lobby`）與核心層零 `bubbletea`/`lipgloss` 規則皆完全綠燈，同時把 `charm.land/lipgloss` 加入 `forbiddenCoreFrameworks` 以強化防線。
