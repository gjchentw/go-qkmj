# Design

## Context

`go-kittyd` 透過 `kittyd.Config.Dist`（`http.FileSystem`）允許下游替換前端靜態目錄，並透過 `RenderIndexHTML` 安全注入 `kittyd.Config.UI` JSON（`<script id="kittyd-config">`）。然而 `go-kittyd` 不提供局部 HTML/JS slot，且內嵌的 `Sarasa Fixed TC` 離線 WOFF2 字型 chunks 體積較大，不應重複複製到 `go-qkmj`。

## Goals / Non-Goals

**Goals:**
- 在不修改 `go-kittyd` 的前提下，於 `go-qkmj` 提供完整且輕量的客製化 `xterm.js` Web 前端。
- 透過 Overlay `http.FileSystem` 重用 `go-kittyd/frontend.GetFileSystem()` 的離線 `Sarasa Fixed TC` 字型資源。
- 截圖由 `term.buffer.active` 直接重繪成 2× DPI 2D PNG Canvas，確保 WebGL 與 DOM fallback 皆能產生清晰截圖。
- 行動裝置（手機／平板）專屬的可收合底部操作列，桌面版保持乾淨無多餘按鍵列。

**Non-Goals:**
- 不修改 `go-kittyd` 上游 API 或前端程式碼。
- 不實作伺服器端 WebSocket 會話續傳（斷線重連會建立全新會話並回到登入畫面）。
- 不實作自動重連退避（僅在斷線時顯示手動「重新連線」按鈕）。
- 不在快捷選單放入管理員／版主指令（`/broadcast`、`/kill`、`/ban`、`/unban`、`/role`、`/shutdown`）。

## Decisions

### 1. Overlay `http.FileSystem` 掛載模式
在 `internal/adapter/web/frontend_fs.go` 實作 `overlayFS`：
- 優先開啟 `web/frontend.GetFileSystem()`（內嵌 `dist/`，含 `index.html` 與客製化 `assets/*`）。
- 找不到檔案（`os.ErrNotExist`）時，回落至 `github.com/gjchentw/go-kittyd/frontend.GetFileSystem()`（主要提供 `fonts/*` 的 `Sarasa Fixed TC` WOFF2 chunks 與 CSS）。
- **替代方案**：將 WOFF2 複製進 `go-qkmj`（增加 repo 體積且難以同步更新）或修改 `go-kittyd` 新增 JS/CSS 注入（增加上游耦合與發版成本）。Overlay 最簡潔且零重複。

### 2. 前端目錄與建置策略
- 放置於 `web/frontend/`（比照 `go-kittyd/frontend/` 結構）：`package.json`、`vite.config.ts`、`tsconfig.json`、`index.html`、`src/`、`embed.go`、`dist/`。
- `src/` 模組切分：
  - `main.ts`：讀取 `#kittyd-config`、初始化 `xterm.js`（`FitAddon`、`Unicode11Addon`、`WebglAddon` + DOM fallback）、`80×24` 縮放排版（複用相同比例演算法，並扣除工具列與展開中行動操作列高度）、管理 WebSocket 連線生命週期。
  - `layout.ts`：固定格線縮放計算（考量 `toolbar` 與展開中 `mobile-footer` 之可用高度，避免遮蔽底部訊息列）。
  - `screenshot.ts`：讀取 `term.buffer.active`（所有 `rows` × `cols`、字元寬度、`isBold`/`isUnderline`/`isInverse`/`isDim`、ANSI 16/256/RGB 色盤與 theme 色彩），以 `devicePixelRatio`（最低 2×）繪製至離屏 `<canvas>` 輸出 PNG Blob。提供 `copyScreenshotToClipboard()` 與 `saveScreenshot()`（支援 `navigator.canShare` 檔案分享，否則 `<a download>`）。
  - `commands.ts`：定義精選分組 Slash Command 定義表（`group`, `label`, `command`, `autoSubmit`）。
  - `mobile_keys.ts`：定義動作鍵（`0`–`6`）、導覽鍵（`Esc`、`\t`、`\r`、` `、`\x1b[D`、`\x1b[C`）與快速出牌鍵（`a`–`q`），僅在觸控裝置（`matchMedia('(pointer: coarse)')` 或 `(hover: none)`）啟用顯示。
- `dist/` 建置產物透過 `//go:embed dist/*` 嵌入，使 `go build` / `go test` / `GOWORK=off make check` 在無 Node.js 環境下也能直接編譯通過。

### 3. 連線狀態與手動重連
- 狀態機：`connecting`（連線中）→ `connected`（已連線）→ `disconnected`（已斷線）。
- 斷線時：
  - 保留終端機最後畫面供玩家檢視或截圖，並輸出 `cfg.closeMessage`。
  - 顯示明確的「重新連線」按鈕（未斷線時隱藏或停用，不自動重連）。
- 點擊「重新連線」時：
  - 呼叫 `term.reset()` 清除舊畫面與緩衝（避免登入畫面殘留舊牌局）。
  - 重新建立 `WebSocket(wsUrl)`，連線開啟後立即送出 `{"type":"resize","rows":...,"cols":...}` 並 `term.focus()`。

### 4. Slash Command 快捷選單
分三組呈現於下拉／抽屜選單：
- **大廳**：`/table`（牌桌）、`/free`（空桌）、`/player`（線上）、`/serv`（開桌）、`/join `（入桌，僅預填）
- **牌桌**：`/who`（同桌）、`/ai`（加電腦）、`/delbot`（踢電腦）、`/leave`（離桌）
- **其他**：`/stat`（戰績）、`/help`（說明）、`/beep`（音效）、`/quit`（離開）
點擊後關閉選單、寫入終端機（`autoSubmit: true` 附帶 `\r`，`false` 不附帶），並立刻 `term.focus()`。

### 5. 行動裝置底部操作列
- 以 CSS `@media (pointer: coarse), (hover: none)` 與 JS 偵測決定顯示，**桌面滑鼠環境預設隱藏**，確保 `80×24` 畫面最大化。
- 預設可收合，展開後固定三列精簡觸控按鈕：
  1. 動作鍵：`0過`、`1吃`、`2碰`、`3槓`、`4胡`、`5聽`、`6九`
  2. 導覽鍵：`Esc`、`Tab`、`Enter`、`Space`、`←`、`→`
  3. 打牌鍵：`A`–`Q`（送出小寫 `a`–`q`，與 `input.go` 之 `quickDiscardIndex` 相容且避免意外切換大小寫狀態）
- 所有按鈕加上 `pointerdown` `preventDefault()` 或點擊後立即 `term.focus()`，但行動端要避免誤觸叫出系統軟鍵盤干擾操作列（可依 `input` 元素狀態處理，使用直接 `sendData()` 送出 bytes 而非依賴軟鍵盤）。

## Risks / Trade-offs

- **字型載入時機**：`screenshot.ts` 繪製前需 `await document.fonts.ready`，確保 `Sarasa Fixed TC` 已就緒，否則方框線條與中文可能錯位。
- **行動 Safari 剪貼簿權限**：`navigator.clipboard.write([new ClipboardItem(...)])` 需在 HTTPS 與使用者手勢上下文中執行；失敗時顯示 Toast 提示改用「下載／存相簿」。
- **WebGL 與 DOM 字寬一致**：`layout.ts` 需在工具列或行動操作列展開／收合時重新觸發 `scheduleLayout()`，避免終端機畫面被遮擋。
- **與 `go-kittyd` 升級同步**：Overlay 僅依賴 `go-kittyd` 的 `fonts/` 靜態路徑結構與 `#kittyd-config` JSON 欄位，升級 `go-kittyd` 時需確認測試覆蓋 `fonts/` 回落與 `RenderIndexHTML` 注入。
