# Proposal

## Why

在全面改用 `xterm.js` 內建 DOM 渲染器後，於 Acer Chromebook Tab 10 橫放時觀察到兩個問題：
1. **固定格線持續震盪縮放**：`applyLayout()` 在修改 `term.options.fontSize` 後無條件再排程 `scheduleLayout()`，而 `DomRenderer._updateDimensions()` 對字元高度做 `Math.ceil(charHeight * dpr)` 量化，導致相鄰整數字級 `N` 與 `N+1` 的量測比例呈非單調跳動，在橫放臨界視窗高度下陷入 `N ↔ N+1` 60 FPS 無限來回縮放。
2. **大廳邊框與文字未對齊**：`Sarasa Fixed TC` 由 `go-kittyd` 依 `unicode-range` 切分為數百個延遲載入的 WOFF2 chunks。`waitForFonts()` 未帶盒線與中文字元樣本預載，且 `document.fonts` `loadingdone` 事件僅呼叫 `term.refresh()` 而未清空 `DomRenderer` 內部 `WidthCache`，導致首次以系統 fallback 字型量測出的錯誤寬度永久留存在快取並套用錯誤 `letter-spacing`，使大廳右邊框 `│` 錯位。

## What Changes

- **固定格線字級收斂與震盪鎖定（`web/frontend/src/layout.ts`、`web/frontend/src/main.ts`）**：
  - 於 `layout.ts` 新增純函式狀態機 `FontSizeStabilizer`（或 `createFontSizeStabilizer`），以四捨五入後之視窗尺寸鍵值（`Math.round(vw)xMath.round(vh)`）追蹤單次排版收斂過程。
  - 同一視窗尺寸下限制最大微調輪數並偵測相鄰字級循環震盪（`N ↔ N+1`）；一旦偵測到震盪或達收斂上限，立即鎖定較小且不超界的字級、由 `computeDownscaleFactor` 處理細微縮放並停止重排，徹底消除無限縮放閃動。
  - 視窗實際變動（旋轉、全螢幕、收合底部操作列）或字型重載時重置收斂狀態以重新擬合。
- **DOM 渲染器字型預載與 `WidthCache` 重置（`web/frontend/src/main.ts`）**：
  - `waitForFonts()` 改傳入含盒線（`─│┌┐└┘├┤┬┴┼═║╔╗╚╝╠╣╦╩╬█▉▇★※`）與核心大廳／牌桌中文字元之樣本字串，讓首幀即載入對應 `Sarasa Fixed TC` WOFF2 chunks。
  - 實作 `invalidateDomFontMetrics()`，在 `document.fonts` `loadingdone` 事件觸發（且經短防抖合併同批次下載之多個 chunks）時，透過 `xterm.js` 公開 `term.options.fontFamily` 切換再還原，同步觸發 `DomRenderer._handleOptionsChanged()` 清空內部 `_widthCache`、重測 `_charSizeService` 與重設 `defaultSpacing`，再執行全畫面重繪與一次收斂排版，確保大廳與牌桌邊框精準對齊。
- **前端單元測試覆蓋（`web/frontend/test/`）**：
  - 使用 Node 22 內建 `node:test` 新增無額外 npm 依賴的單元測試，驗證字級震盪鎖定（模擬 `N ↔ N+1` 量化階梯跳動）、視窗變動重置與 `invalidateDomFontMetrics()` 行為，並於 `web/frontend/package.json` 新增 `test` script。

## Capabilities

### New Capabilities

（無新增獨立 capability）

### Modified Capabilities

- `adapter/web-frontend`: 更新 `固定使用 xterm.js 內建 DOM 渲染器（不載入 WebGL）` 與 `全螢幕切換與響應式排版`，納入固定格線字級收斂防震盪機制、盒線／中文字型預載及 `loadingdone` 清空 DOM 字寬快取要求。

## Impact

- 前端程式碼與測試：`web/frontend/src/layout.ts`、`web/frontend/src/main.ts`、`web/frontend/package.json`、`web/frontend/test/layout.test.ts`（及重建 `web/frontend/dist/`）。
- 相容性：純前端穩定性修正，不變更 Go 公開 API、WebSocket 協定或依賴套件（零新增 npm 依賴）。
