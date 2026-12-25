# Proposal

## Why

使用者於 Web 前端首次點擊「複製」或「下載」終端機截圖時，常出現框線（`╭╮╰╯─│├┤┬┴┼`）斷裂與交點錯位，但第二次截圖又恢復正常。根因是 `go-kittyd` 的 `Sarasa Fixed TC` 採 `unicode-range` 分塊 WOFF2 載入，而活畫面 `xterm.js` 開啟 `customGlyphs: true` 以向量繪製框線、從未觸發下載框線 WOFF2 chunk；`screenshot.ts` 繪製時只等待無參數的 `document.fonts.ready` 且直接以 `fillText()` 繪製框線，導致首次截圖 fallback 到系統預設等寬字型而跑版。此外 `cellH = fontSize * 1.0` 搭配 `textBaseline = 'top'` 亦會讓反白字元（如 `莊`／`東`）輕微貼邊。

## What Changes

- **框線與方塊字元改用幾何向量自繪（`web/frontend/src/screenshot.ts`）**：
  - 比照 `xterm.js` `customGlyphs: true`，對 `go-qkmj` 使用之框線字元（`─│┌┐└┘├┤┬┴┼╭╮╰╯═╞╤╡` 等）以格子中心與邊界座標精準繪製線段與圓弧，確保首次截圖即零縫隙無縫相接、完全不依賴字型框線 chunk。
  - 對區塊圖元（`█▀▄▂▇▌▐▎▊▉` 等，用於牌背與立直棒）以精準比例 `fillRect` 繪製。
- **依畫面實際字元預載 WOFF2 字型**：
  - 繪製前先掃描 `term.buffer.active` 收集去重字元，透過 `document.fonts.load('400 ...', uniqueChars)` 與 `700`（附 1500ms 逾時保護）預先載入當前畫面所需的中文字型 chunk，確保首次截圖即完整呈現 `Sarasa Fixed TC`。
- **格子比例與垂直置中微調**：
  - 改用 `textBaseline = 'middle'` 繪於 `y + cellH / 2`，並使用與活終端一致的格子高寬比（由 `.xterm-screen` 實測或 fallback `1.2`），消除反白字貼邊。

## Capabilities

### New Capabilities
（無）

### Modified Capabilities
（無；純截圖渲染品質缺陷修正，既有 `adapter/web-frontend` 截圖規格契約維持不變。`.openspec.yaml` 已設定 `skip_specs: true`。）

## Impact

- 修改：`web/frontend/src/screenshot.ts`。
- 不影響：Go 程式碼、`main.ts`、`style.css` 與既有測試。
