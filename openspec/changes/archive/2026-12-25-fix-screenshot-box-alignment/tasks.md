# Tasks

## 1. 修正截圖字型預載、向量框線自繪與垂直置中

- [x] 1.1 修改 `web/frontend/src/screenshot.ts`：新增 `ensureBufferFontsLoaded` 依畫面去重字元預載 WOFF2 chunks（附逾時保護）。
- [x] 1.2 修改 `web/frontend/src/screenshot.ts`：新增 `drawCustomGlyph` 幾何向量繪製框線（`─│┌┐└┘├┤┬┴┼╭╮╰╯═╞╤╡` 等）與方塊圖元（`█▀▄▂▇▌▐▎▊▉` 等），並調整 `cellH` 比例與 `textBaseline = 'middle'` 垂直置中。

## 2. 驗證與 Pre-Archive Gate

- [x] 2.1 執行 `make web-build`、`make check && GOWORK=off make check` 與 `openspec validate fix-screenshot-box-alignment --strict`。
