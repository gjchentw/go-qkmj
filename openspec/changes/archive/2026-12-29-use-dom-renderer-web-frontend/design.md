# Design

## Context

實測已確認 EOL Acer Chromebook Tab 10（ChromeOS 116／ARM Mali-T860）連線 `go-qkmj` 時，WebSocket、`term.write()`、`term.buffer.active` 與 `Sarasa Fixed TC` 字型皆正常運作（由 `screenshot.ts` 2D Canvas 重繪下載之 PNG 具完整登入畫面可證實），唯一失效處為 `@xterm/addon-webgl` 的 WebGL2 渲染管線靜默輸出黑屏且不觸發 `webglcontextlost`。動機與範圍請見 [proposal.md](proposal.md)。

`go-qkmj` 網頁終端為固定 `80×24`（1,920 格、無 scrollback）的回合制文字麻將介面，每局僅有低頻率畫面更新；而 `go-kittyd` 的 `kittyd.UIConfig` 已內建 `Renderer: kittyd.RendererDOM` 欄位，可直接於 Go 端對齊預設組態。

## Goals / Non-Goals

**Goals:**
- 前端全面使用 `xterm.js` 內建 DOM 渲染器，徹底根除跨裝置 WebGL2 shader 與 GPU 合成器靜默黑屏。
- 自 `web/frontend` 完全移除 `@xterm/addon-webgl` 依賴以縮減 bundle 體積與維護面。
- 同步將 `internal/adapter/web/gateway.go` 的 `defaultUIConfig().Renderer` 設為 `kittyd.RendererDOM`，維持前後端組態一致性。
- 移除 `#terminal-wrap` 無條件 `will-change: transform`，避免舊版 GPU 合成層問題與 DOM 文字縮放模糊。

**Non-Goals:**
- 不提供 `?renderer=...` URL 查詢參數、不新增工具列渲染器切換按鈕、不新增 `localStorage` 偏好。
- 不新增 `web.WithUIRenderer` option 或 `qkmj-server` CLI flag／環境變數（沿用既有 `WithUIConfig`）。
- 不修改 `go-kittyd` 套件本身。

## Decisions

### 1. 全面改用 DOM 渲染器並移除 `@xterm/addon-webgl`（取代 WebGL2 像素自檢或動態載入）
- **決策**：自 `web/frontend/package.json` 與 `web/frontend/src/main.ts` 完整移除 `@xterm/addon-webgl`，固定走 `xterm.js` 內建 DOM 渲染器。
- **考量與替代方案**：
  - *方案 B（WebGL2 `readPixels` 自檢自動降級）*：可偵測 shader／framebuffer 繪製失效，但若裝置缺陷發生在 ChromeOS GPU 合成器階段（framebuffer 有值、螢幕合成全黑），`readPixels` 仍可能誤判通過；且仍保留 WebGL2 依賴與 context-loss 風險。
  - *方案 C（保留 `@xterm/addon-webgl` 動態 `import()`）*：在已決定不開放前端切換、亦不新增伺服器 flag 的前提下，保留未使用的 addon 只會增加依賴與安全更新負擔（Dependabot）。
  - 對於 `80×24` 回合制介面，DOM 渲染器僅管理 24 列 `<div>` 與文字 `<span>`，效能充裕且穩定性最高。

### 2. 同步調整 `gateway.go` `defaultUIConfig()` 的 `Renderer` 為 `kittyd.RendererDOM`
- **決策**：在 `internal/adapter/web/gateway.go` 的 `defaultUIConfig()` 明確設定 `Renderer: kittyd.RendererDOM`，並在 `gateway_test.go` 的 `TestGateway_DefaultUIConfigAndRootDistConsistency` 補上 `ui.Renderer == string(kittyd.RendererDOM)` 斷言；若 `validateUIConfig` 收到非法 `Renderer` 值（非空且非 `auto`/`webgl`/`dom`），可順帶檢查或沿用既有驗證邊界。
- **理由**：讓 `GET /` 與 `GET /dist/` 注入的 `#kittyd-config` JSON 如實反映 `"renderer": "dom"`，避免檢視 HTML 組態與實際前端行為不一致。

### 3. 移除無條件 `will-change: transform` 並以 `term.refresh` 觸發 DOM 重繪
- **決策**：
  - 自 `web/frontend/src/style.css` 的 `body.mode-fixed #terminal-wrap` 移除 `will-change: transform;`（僅透過 `wrap.style.transform` 在 `finalScale < 0.999` 時縮放，未縮放時保持一般文件流渲染）。
  - 在 `web/frontend/src/main.ts` 中，`applyLayout()` 字級變更與 `document.fonts` `loadingdone` 事件改呼叫 `term.refresh(0, Math.max(0, term.rows - 1))`（取代語意屬於 WebGL atlas 的 `term.clearTextureAtlas()`）。
  - 在 `Terminal` 建立選項中移除 WebGL 專用選項或保留相容選項（`customGlyphs`、`rescaleOverlappingGlyphs` 在 DOM 渲染器下無副作用，可評估移除或保留乾淨組態；確認 `xterm.js` v6 行為以保持最小變更）。

## Risks / Trade-offs

- **[極少數非整數縮放比例下 DOM 框線可能出現細微次像素接縫]** → `Sarasa Fixed TC` 本身已具等寬對齊框線字元，且 `layout.ts` 優先計算整數 `fontSize` 並僅於超界時等比縮小；對麻將牌桌可讀性無實質影響，換取 100% 消除老舊裝置黑屏與 tab 切換 context-loss 問題。
- **[既有呼叫端若透過 `WithUIConfig` 傳入 `Renderer: kittyd.RendererWebGL`]** → 前端不再載入 `@xterm/addon-webgl`，仍會安全以 DOM 渲染器顯示而不報錯；在 `proposal.md` 與 `specs/` 明確記錄前端固定為 DOM 渲染器。
