# Design

## Context

`web/frontend/src/screenshot.ts` 直接重繪 `term.buffer.active` 到離屏 2D `<canvas>`。由於 `Sarasa Fixed TC` 透過 `cn-font-split` 切成多個 `unicode-range` WOFF2 chunk，首次呼叫 `fillText` 繪製尚未觸發載入的區段（特別是活畫面由 `xterm.js` `customGlyphs: true` 自繪而從未下載的 `U+2500–U+257F` 框線區段）時，Canvas 2D 會立即以系統字型繪製並才在背景下載 WOFF2，造成「第一次截圖跑版、第二次正常」的現象。

## Decisions

### 1. 動態字型 Chunk 預載（`ensureBufferFontsLoaded`）
- 繪製前掃描 `term.buffer.active` 可視 `rows × cols`，收集非空白、非幾何自繪之去重字元組成 `sample` 字串。
- 若 `sample.length > 0` 且 `'fonts' in document`，以 `Promise.race` 等待：
  - `Promise.allSettled([document.fonts.load(\`400 ${fontSize}px ${fontFamily}\`, sample), document.fonts.load(\`700 ${fontSize}px ${fontFamily}\`, sample), document.fonts.ready])`
  - 1500ms 逾時保護（避免離線／異常環境卡住剪貼簿手勢）。
- 預載完成後再量測 `measureText('M')` 取得 `cellW`，確保連 `cellW` 也不受未載入字型影響。

### 2. 幾何向量自繪框線與方塊（`drawCustomGlyph`）
實作純函式 `drawCustomGlyph(ctx, ch, x, y, drawW, cellH, fg): boolean`：
- 線寬 `lw = Math.max(1, Math.round(Math.min(drawW, cellH) / 14))`（與 `Sarasa Fixed TC` 視覺線重接近且在 2× DPR 下銳利），中心座標 `cx = x + drawW / 2`、`cy = y + cellH / 2`。
- 單線框線（`─`、`│`、`┌`、`┐`、`└`、`┘`、`├`、`┤`、`┬`、`┴`、`┼`）：從格子中心畫至精準邊界 `(x, x+drawW, y, y+cellH)`，線段端點不留縫隙。
- 圓角框線（`╭`、`╮`、`╰`、`╯`）：使用 `arcTo`（半徑 `r = Math.min(drawW, cellH) * 0.45`）精準連接至對應邊界中點 `(cx, y/y+cellH)` 與 `(x/x+drawW, cy)`。
- 雙線框線（`═`、`║`、`╞`、`╤`、`╡`、`╔`、`╗`、`╚`、`╝`）：以中心偏移 `±gap` 繪製平行雙線。
- 方塊圖元（`█`、`▀`、`▄`、`▂`、`▇`、`▌`、`▐`、`▎`、`▊`、`▉`）：依 Unicode 標準比例以 `fillRect` 繪製。
- 回傳 `true` 時略過 `fillText(ch)`；其餘字元（中文牌面、英數、標點、`◇`、`★`）照常走 `fillText`。

### 3. 格子高寬比與垂直置中
- `cellH` 優先從活終端 `term.element?.querySelector('.xterm-screen')` 取得實際 `cellH / cellW` 比例（合理範圍 `[1.6, 2.6]`，因 `cellW ≈ 0.5em`、`cellH ≈ 1.15–1.25em`），否則 fallback 為 `Math.ceil(fontSize * Math.max(1.18, lineHeightRatio))`。
- 一般文字使用 `ctx.textBaseline = 'middle'` 繪於 `y + cellH / 2`（並加微小視覺居中修正），讓中文牌面與反白 `莊`/`東` 居中不貼邊。

## Risks / Trade-offs

- **Safari 剪貼簿使用者手勢逾時**：`navigator.clipboard.write` 在部分瀏覽器對非同步前導工作時間敏感；因為字型 WOFF2 皆為本機同源內嵌資源（數 ms 內完成），加上 `drawCustomGlyph` 已免去框線 chunk 下載，且設 1500ms 上限，不會造成明顯延遲。
