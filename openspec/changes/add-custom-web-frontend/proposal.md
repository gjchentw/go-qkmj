# Proposal

## Why

`go-qkmj` 已於 `https://qkmj.win`（`wss://qkmj.win`）上線，但目前直接使用 `go-kittyd` 預設的極簡 `xterm.js` 前端：斷線後只能整頁重新整理、無法擷取或分享牌局畫面、不方便快速輸入常用斜線指令，且在手機與平板上缺乏直接點擊打牌與動作按鍵的操作列。

## What Changes

- 在 `go-qkmj` 自建輕量客製化 Web 前端（`web/frontend/`），打包後透過 `go:embed` 嵌入並以 Overlay `http.FileSystem` 掛載於 `kittyd.Config.Dist`，**不改動 `go-kittyd`**，同時沿用 `go-kittyd` 內嵌的 `Sarasa Fixed TC` 離線 WOFF2 字型 chunks。
- 新增頂部／浮動精簡工具列：
  - **連線狀態燈號**（連線中／已連線／已斷線）與**手動重新連線**按鈕（斷線時不自動重連、免 refresh 即可重新建立 `wss://` 連線）。
  - **終端機畫面截圖**：直接從 `xterm.js` `term.buffer.active` 重繪為高解析 2D PNG Canvas（同時支援 WebGL 與 DOM fallback，字體清晰不黑屏），提供**複製到剪貼簿**與**下載／存入相簿**（行動端支援 Web Share API 檔案分享並以 `<a download>` 降級）。
  - **常用 Slash Command 快捷選單**：依「大廳 / 牌桌 / 其他」分組；無參數指令直接送出（含 `\r`），有參數指令（`/join `）僅預填並 focus 終端機。
  - **全螢幕切換**按鈕（不支援時安全降級）。
  - 非阻塞 Toast 提示訊息（截圖成功／複製失敗等回饋）。
- 新增**僅行動裝置（手機／平板）顯示**之可收合底部操作列（footer）：
  - 動作按鍵列：`0` 過、`1` 吃、`2` 碰、`3` 槓、`4` 胡、`5` 聽、`6` 九。
  - 導覽按鍵列：`Esc`、`Tab`、`Enter`、`Space`、`←`、`→`。
  - 快速出牌按鍵列：`A`–`Q`（對應 17 張手牌）。
  - 桌面版（非觸控／精細指標）不顯示此底部鍵列，避免壓縮 `80×24` 畫面空間。
- 更新 `internal/adapter/web` 與相關建置流程（`Makefile` / `Dockerfile`），確保前瞻相容與獨立編譯。

## Capabilities

### New Capabilities
- `adapter/web-frontend`: 定義 `go-qkmj` 客製化 `xterm.js` Web 前端體驗契約，涵蓋與 `go-kittyd` 字型 Overlay 整合、連線狀態與手動重連、buffer 重繪高解析 PNG 截圖（剪貼簿／下載）、分組 Slash Command 快捷選單、行動裝置專屬可收合底部操作列（`0–6`、`A–Q` 與導覽鍵）及全螢幕切換。

### Modified Capabilities
- `adapter/web-gateway`: 既有「根路徑 / Protocol Upgrade 分流、Fallback 與 /ws 相容」維持不變，但前端靜態資產改由 `go-qkmj` Overlay `http.FileSystem` 供應（優先讀取客製前端，字型 chunks 回落至 `go-kittyd/frontend.GetFileSystem()`）。

## Impact

- 新增：`web/frontend/`（Vite + TypeScript + `xterm.js` v6 相關依賴、建置腳本與嵌入檔 `embed.go`）。
- 修改：`internal/adapter/web/gateway.go`（建立 Overlay `http.FileSystem` 傳給 `kittyd.Config.Dist`）、相關單元測試。
- 修改：`Makefile`（新增前端 build 目標或確認靜態 dist 嵌入流程）、`Dockerfile`（若需在容器建置期打包或確保 dist 已提交）。
- 不影響：`go-kittyd`、`internal/rules`、`internal/table`、`internal/lobby`、`internal/tui`、`internal/adapter/ssh`。
