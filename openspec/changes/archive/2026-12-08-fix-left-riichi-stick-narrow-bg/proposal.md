# Proposal

## Why

在預設的 **Narrow UTF-8** 終端顯示模式（包含 `go-kittyd` 網頁終端與標準 SSH 客戶端）中，上家（左側牌區）宣告聽牌時畫出的立直棒呈現「兩條紅色直線」的視覺缺陷：

- `GlyphSet` 為 Narrow UTF-8 配對了 `RiichiLeft = " ▎"`（欄 6 空白、欄 7 為左四分之一方塊 `▎`），原本設計用來與下家 `RiichiRight = "▊ "`（欄 50 左四分之三紅條、欄 51 空白）呈左右 0.75 欄鏡像對稱。
- 然而 `renderLeftSeat` 直接呼叫 `c.WriteString(row, 6, gs.RiichiLeft, state.Palette.RiichiInvStyle())`，將 `RiichiInvStyle()`（黑字紅底 `FG=#000000, BG=#e03e3e`；無色模式為 `Reverse+Bold`）同時套用到欄 6 的前導空白 `' '` 與欄 7 的 `'▎'`。
- 結果欄 6 變成整格實心紅塊（緊貼上家綠色牌背無留縫），欄 7 呈現左側 0.25 欄黑線與右側 0.75 欄第二條紅線，違背 QKMJ 0.95 基線「一條紅色的粗線，緊鄰手牌的一側留一道細縫」與左右立直棒鏡像對稱規格。

## What Changes

- **修正 Narrow UTF-8 上家立直棒背景色套用邊界（`internal/tui/render_seats.go`）**：
  - 抽出 `drawLeftRiichiStick` 輔助函式：在 `GlyphModeNarrow` 下，欄 6 寫入不帶背景／反白樣式之預設空白 `' '`（`CellStyle{}`），僅對欄 7 `'▎'` 套用 `pal.RiichiInvStyle()`；`GlyphModeWide`（2 欄單字元 `'▎'`）與 `GlyphModeASCII`（`"||"`）維持原樣。
  - 修正後上家（欄 6 透明 1.00 欄 + 欄 7 左 0.25 暗縫 + 右 0.75 紅條）與下家（欄 50 左 0.75 紅條 + 右 0.25 透明 + 欄 51 透明 1.00 欄）呈現精確 0.75 欄鏡像對稱，且於 `ColorLevelNone` 無色模式下同步消除欄 6 雙反白條缺陷。
- **補齊上家立直棒單紅條與無色模式迴歸測試（`internal/tui/render_table_test.go`）**：
  - 更新 `TestRenderTableCanvas_FourSeatRiichiSticksAndPersistentTing` 嚴格驗證 Narrow UTF-8 下欄 6 為預設無背景空白（`CellStyle{}`）、欄 7 為 `▎`＋`RiichiInvStyle()`，並驗證 `ColorLevelNone`、Wide CJK 與 Pure ASCII 行為正確。

## Capabilities

### New Capabilities
<!-- 無新增獨立 capability，屬於既有立直棒渲染之缺陷修復 -->

### Modified Capabilities
- `tui/tile-rendering`: 明定 Narrow UTF-8 模式下上家立直棒 ` ▎` 僅對欄 7 之 `▎` 套用黑字紅底（無色為反白粗體），欄 6 留白格必須維持無背景／無反白之預設樣式，確保僅呈現單一條紅線並與下家 `▊ ` 鏡像對稱。

## Impact

- 受影響套件與檔案：
  - `internal/tui/render_seats.go`
  - `internal/tui/render_table_test.go`
- 經全套件掃描所有 `BG`/`Reverse` 樣式呼叫點，確認 `renderLeftSeat` 為唯一將含背景色樣式套用至前導空白之處；不影響規則引擎、牌桌執行期與外部相依。
