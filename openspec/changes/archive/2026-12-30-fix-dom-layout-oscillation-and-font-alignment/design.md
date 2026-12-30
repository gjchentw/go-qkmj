# Design

## Context

詳見 [proposal.md](proposal.md)。切至純 DOM 渲染器後，於 Acer Chromebook Tab 10 橫放實測發現兩個由 DOM 渲染器特性引發的缺陷：
1. `xterm.js` `DomRenderer._updateDimensions()` 使用 `Math.ceil(charHeight * dpr)` 與 `Math.round(canvasHeight / dpr)`，造成實測 `cellHeightPerPx` 隨字級非單調階梯跳動；`applyLayout()` 沒有收斂上限或震盪偵測，在臨界視窗尺寸下陷入 `N ↔ N+1` 60 FPS 無限震盪。
2. `DomRenderer` 內部 `WidthCache`（`Yr`）會快取首次量測到的每個字元寬度並套用 inline `letter-spacing`。由於 `Sarasa Fixed TC` 以 `unicode-range` 切分為數百個 WOFF2 chunks，若字元在 chunk 下載完成前即被繪製，快取會永久記住系統 fallback 字型（如 ChromeOS 的 Noto／DejaVu）的寬度；而 `term.refresh()` 不會清除 `WidthCache`，導致大廳右邊框 `│` 參差錯位。

## Goals / Non-Goals

**Goals:**
- 保證 `applyLayout()` 在任何視窗尺寸、DPR 與字型量化階梯下，最多 3 輪內必然收斂並停止排程，徹底消除橫放無限縮放。
- 首幀即預載 `Sarasa Fixed TC` 的盒線與核心大廳／牌桌中文字元，並在任何後續 WOFF2 chunk `loadingdone` 後清空 `DomRenderer._widthCache`、重測字寬並重新對齊邊框。
- 維持零新增外部 npm 依賴，直接使用 Node 22 內建 `node:test` 驗證收斂狀態機與字型重置邏輯。

**Non-Goals:**
- 不重新引入 `@xterm/addon-webgl`，不修改 `go-kittyd` 或 `xterm.js` 內部私有欄位（僅透過公開 `term.options` API）。
- 不修改 Go 端 TUI 寬度計算邏輯（已於先前截圖確認 `term.buffer.active` 與 `Sarasa Fixed TC` 字寬本身完全對齊）。

## Decisions

### 1. 獨立可測的固定格線字級收斂器（`web/frontend/src/layout.ts`）
- **決策**：在 `layout.ts` 新增 `FontSizeStabilizer`（純 TypeScript，無 DOM 依賴）：
  - 以整數四捨五入視窗鍵值 `viewportKey = "${Math.round(vw)}x${Math.round(vh)}"` 過濾次像素抖動。
  - 當 `viewportKey` 改變或手動呼叫 `reset()` 時，重置 `visitedFontSizes`、`passes = 0` 與 `lockedFontSize = null`。
  - 每次 `step(viewportKey, currentFontSize, proposedFontSize)`：
    - 若已鎖定（`lockedFontSize !== null`）：直接回傳 `{ fontSize: lockedFontSize, shouldReschedule: false }`。
    - 若 `proposedFontSize === currentFontSize`：已穩定收斂，設 `lockedFontSize = currentFontSize`，回傳 `shouldReschedule: false`。
    - 若 `visitedFontSizes.has(proposedFontSize)`（偵測到 `N ↔ N+1` 震盪）或 `passes >= MAX_CONVERGENCE_PASSES`（預設 3）：鎖定 `Math.min(currentFontSize, proposedFontSize)`，回傳 `{ fontSize: chosen, shouldReschedule: false }`（呼叫端若 `chosen !== currentFontSize` 只需套用一次該字級並立即重算 `finalScale`，不再排程新 rAF）。
    - 否則加入 `visitedFontSizes`、`passes++`，回傳 `{ fontSize: proposedFontSize, shouldReschedule: true }`。
- **替代方案**：僅用固定常數 `cellHeightPerPx` 不回讀 DOM 高度。但不同平台／字型 fallback 下實際行高比例差異很大，仍需實測回饋，因此「實測回饋 + 震盪鎖定」兼顧精準度與必然終止性。

### 2. 預載盒線／常用中文字元 + 防抖切換 `term.options.fontFamily` 清空 `DomRenderer._widthCache`
- **決策**：
  - 在 `waitForFonts()` 呼叫 `document.fonts.load('400 <size>px "Sarasa Fixed TC"', PRELOAD_FONT_SAMPLE)` 與 `700` 字重，樣本包含 ASCII、完整盒線／方塊／符號字元（`─│┌┐└┘├┤┬┴┼═║╔╗╚╝╠╣╦╩╬█▉▇★※`）及大廳登入常用繁體中文字元。
  - 實作可單測輔助函式 `invalidateDomFontMetrics(term, canonicalFontFamily)`：透過對 `term.options.fontFamily` 切換一個語意等價之空白差異字串（`canonical + ' '`）再立即切回 `canonical`（已驗證 `xterm.js` v6 `OptionsService` 為同步派發事件），同步觸發 `DomRenderer._handleOptionsChanged()` → `WidthCache.setFont()`（呼叫 `_widthCache.clear()`）、`_setDefaultSpacing()` 與 `CharSizeService.measure()`，再由 `term.refresh()` 排入單次 rAF 重繪。
  - 在 `document.fonts` 的 `loadingdone` 事件中檢查 `(event as FontFaceSetLoadEvent).fontfaces?.length`，並以 60ms 防抖合併同批次完成的多個 WOFF2 chunks，避免每下載一個 chunk 就重算一次，並於刷新字寬後呼叫 `stabilizer.reset()` 與 `scheduleLayout()` 重新對齊。
- **替代方案**：直接存取 `term._core._renderService._renderer.value._widthCache.clear()`。違反封裝且高度脆弱，一旦 `xterm.js` 小版本改名內部欄位即失效；透過公開 `term.options.fontFamily` 切換則 100% 走官方事件鏈且無視覺閃爍（同一個 microtask 內切回原值，瀏覽器不會 paint 中間狀態）。

### 3. 前端單元測試組織（`web/frontend/test/`）
- **決策**：新增 `web/frontend/test/layout.test.ts`，直接使用 Node 22 內建 `node:test` 與 `node:assert/strict`（`npm --prefix web/frontend test`），不新增任何 `devDependencies`，亦不影響既有 `tsconfig.json`（僅涵蓋 `src/`）。

## Risks / Trade-offs

- **[極端情況下 `fontFamily` 尾隨空白若未來被 `xterm.js` trim 正規化]** → 在 `invalidateDomFontMetrics` 中改用標準語意等價寫法：先比較切換是否生效（若 `canonical` 結尾為 `, monospace` 則暫切 `${canonical}, sans-serif` 再切回 `canonical`），確保即使未來 `xterm.js` 對字串做 `trim()` 仍保證觸發 `onOptionChange` 與 `WidthCache.setFont()`。
- **[字型尚未全部載入前的極短瞬間仍可能出現 fallback 寬度]** → 預載樣本已涵蓋大廳首屏與所有盒線，且任何新出現的中文字 WOFF2 載完後 60ms 內即自動清除快取並對齊，不會永久殘留錯位。
