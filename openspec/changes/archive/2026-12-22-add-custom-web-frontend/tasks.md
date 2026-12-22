# Tasks

## 1. Go Overlay 靜態檔案系統與閘道掛載（TDD）

- [x] 1.1 RED：新增 `internal/adapter/web/frontend_fs_test.go`，驗證 Overlay `http.FileSystem` 優先供應 `web/frontend` 客製資產、缺失路徑（如 `fonts/*`）正確回落至 `go-kittyd/frontend.GetFileSystem()`，以及不存在的檔案回傳 `fs.ErrNotExist`。
- [x] 1.2 GREEN：建立 `web/frontend/embed.go`（嵌入 `dist/*`）與 `internal/adapter/web/frontend_fs.go` 實作 `overlayFS`，並在 `internal/adapter/web/gateway.go` 將其傳入 `kittyd.Config.Dist`。
- [x] 1.3 VERIFY：執行 `make test-race` 確認現有 `GET /`、`#kittyd-config` 注入、`/dist/assets/*` 與 `/dist/fonts/*` 測試皆通過。

## 2. 客製前端骨架與排版模組

- [x] 2.1 初始化 `web/frontend/`（`package.json`、`tsconfig.json`、`vite.config.ts`、`index.html`），安裝 `@xterm/xterm` v6、`@xterm/addon-fit`、`@xterm/addon-unicode11`、`@xterm/addon-webgl` 與 Vite/TypeScript 開發依賴（確保與 `go-kittyd` 版本相容且無 `esbuild#4508` 缺陷）。
- [x] 2.2 實作 `web/frontend/src/layout.ts` 與 `main.ts`：讀取 `#kittyd-config`、載入 `Sarasa Fixed TC` 字型、初始化 `xterm.js`（WebGL + DOM fallback）、實作考量頂部工具列與可收合底部操作列高度的 `80×24` 固定格線縮放排版。

## 3. 連線狀態燈號、手動重連與全螢幕切換

- [x] 3.1 實作連線狀態機（`connecting`／`connected`／`disconnected`）與狀態燈號 UI；斷線時停止自動重連、保留最後畫面並顯示「重新連線」按鈕，點擊後執行 `term.reset()` 並重建 WebSocket 連線（免 refresh）。
- [x] 3.2 實作全螢幕切換按鈕（`requestFullscreen`／`exitFullscreen`，不支援時安全降級／隱藏）與非阻塞 Toast 提示元件。

## 4. 終端機 Buffer 重繪高解析 PNG 截圖

- [x] 4.1 實作 `web/frontend/src/screenshot.ts`：等待字型就緒後直接讀取 `term.buffer.active`（支援寬字元、ANSI 16/256/RGB 色彩、theme 色盤、bold/underline/inverse），以至少 2× DPR 繪製至離屏 2D `<canvas>` 輸出 PNG Blob。
- [x] 4.2 綁定「複製截圖」（`ClipboardItem`，失敗時以 Toast 提示改用下載）與「下載截圖」（行動端支援 Web Share API 檔案分享時優先呼叫，否則觸發 `<a download>`）。

## 5. 分組 Slash Command 快捷選單

- [x] 5.1 實作 `web/frontend/src/commands.ts` 與下拉／抽屜選單 UI：大廳（`/table`、`/free`、`/player`、`/serv`、`/join `）、牌桌（`/who`、`/ai`、`/delbot`、`/leave`）、其他（`/stat`、`/help`、`/beep`、`/quit`）。
- [x] 5.2 區分 `autoSubmit`：無參數指令送出 `<cmd>\r`，有參數指令（`/join `）僅送出文字並 `term.focus()`。

## 6. 行動裝置專屬可收合底部操作列

- [x] 6.1 實作 `web/frontend/src/mobile_keys.ts` 與對應 CSS（`@media (pointer: coarse), (hover: none)`）：桌面滑鼠環境預設隱藏，行動裝置顯示展開／收合切換與三列按鈕（動作 `0–6`、導覽 `Esc`/`Tab`/`Enter`/`Space`/`←`/`→`、打牌 `A–Q` 送出小寫 `a–q`）。
- [x] 6.2 展開／收合時觸發 `scheduleLayout()` 重新縮放 `80×24` 畫面，並避免按鈕點擊誤喚起系統軟鍵盤。

## 7. 建置整合、驗證與 Pre-Archive Gate

- [x] 7.1 在 `Makefile` 新增前端建置指令（如 `web-build`），產出 `web/frontend/dist/` 並納入版控以確保純 Go 環境與 `GOWORK=off` 建置無須 Node.js。
- [x] 7.2 補充整合測試確認 `GET /`、`GET /dist/assets/*` 與 `GET /dist/fonts/*` 回應正確，並執行 `web/frontend` TypeScript 型別檢查與 Vite 建置。
- [x] 7.3 執行完整 `make check && GOWORK=off make check` 並通過 `code-review-and-quality` 五軸審查。
