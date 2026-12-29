# Proposal

## Why

在 EOL 的 Acer Chromebook Tab 10（ChromeOS 116／Rockchip RK3399／ARM Mali-T860）等老舊 GPU 裝置上，Web 前端載入 `@xterm/addon-webgl` 後會出現「WebSocket 已連線、終端 buffer 已有完整畫面，但 WebGL2 畫布靜默輸出全黑且不觸發 context loss 降級」的黑屏問題。由於 `go-qkmj` 是固定 `80×24`（1,920 格、無 scrollback）的回合制麻將介面，使用 `xterm.js` 內建 DOM 渲染器即可流暢繪製且完全免疫跨裝置 WebGL2 驅動與合成器黑屏，因此應全面改用 DOM 渲染器並移除 `@xterm/addon-webgl` 依賴。

## What Changes

- **Web 前端改為固定使用 `xterm.js` 內建 DOM 渲染器**：
  - 從 `web/frontend/package.json` 與 `package-lock.json` 完全移除 `@xterm/addon-webgl` 依賴，精簡前端 bundle。
  - 從 `web/frontend/src/main.ts` 移除 `WebglAddon` 匯入與 `attachWebglWithFallback` 初始化流程，不建立任何 WebGL2 context，亦不開放 URL 參數或工具列渲染器切換。
  - 移除 `web/frontend/src/style.css` 中 `#terminal-wrap` 無條件套用的 `will-change: transform`，避免舊版 ChromeOS／平板在無縮放（`finalScale === 1`）時強制建立 GPU 合成層導致文字模糊或合成異常。
  - 於字型載入完成（`document.fonts` `loadingdone`）與字級變更後透過 `term.refresh` 觸發 DOM 渲染器完整重繪，確保 `Sarasa Fixed TC` 字型套用一致。
- **Web Gateway 預設 UI 組態同步對齊**：
  - 更新 `internal/adapter/web/gateway.go` 的 `defaultUIConfig()`，明確設定 `Renderer: kittyd.RendererDOM`，使伺服器端注入之 `#kittyd-config` 與前端行為一致，同時維持既有 `WithUIConfig` 覆寫能力與驗證，不新增 CLI flag 或新的 Option。

## Capabilities

### New Capabilities

（無新增獨立 capability）

### Modified Capabilities

- `adapter/web-frontend`: 明確規範客製前端固定使用 `xterm.js` 內建 DOM 渲染器、移除 `@xterm/addon-webgl` 依賴與無條件 `will-change: transform`，並更新截圖需求措辭使其與純 DOM 渲染一致。
- `adapter/web-gateway`: 更新 `Web 終端 80×24 最大化 UI 預設組態與覆寫選項`，納入預設 `Renderer: kittyd.RendererDOM`（`#kittyd-config` 輸出 `renderer: "dom"`）。

## Impact

- 前端依賴與程式碼：`web/frontend/package.json`、`web/frontend/package-lock.json`、`web/frontend/src/main.ts`、`web/frontend/src/style.css`、`web/frontend/src/screenshot.ts`（註解同步）。
- Go Web Gateway 與測試：`internal/adapter/web/gateway.go`、`internal/adapter/web/gateway_test.go`。
- 相容性：非破壞性修正，提升老舊 Chromebook、ARM 平板與無硬體加速環境的相容性，並縮減前端靜態資產大小。
