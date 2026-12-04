# Proposal

## Why

在預設的 **Narrow UTF-8** 終端顯示模式（包含 `go-kittyd` 網頁終端、Ghostty 與所有 SSH 客戶端）中，上家（左側牌區）吃／碰副露的右側括號無法正確連成一條直線：上下轉角使用 `gs.TR`（`"─┐"`）與 `gs.BR`（`"─┘"`），直線端點皆落於第 7 欄，但中段誤用左側直線 `gs.V`（`"│ "`，直線落於第 6 欄）而非右封閉直線 `gs.VR`（`" │"`），導致中段直線左移 1 欄而與上下轉角斷開。

## What Changes

- **修正上家副露右括號字形配對（`internal/tui/render_seats.go`）**：
  - 將 `renderLeftMeld` 中非槓副露之中段直線由 `gs.V` 改為 `gs.VR`，使 Narrow UTF-8 模式下上家欄 6–7 的三列括號（`"─┐"` / `" │"` / `"─┘"`）全部對齊於欄 7 無縫銜接，並與下家欄 50–51 之左括號（`"┌─"` / `"│ "` / `"└─"`）呈鏡像對稱；同時保持 Wide CJK（`VR == V`）、Pure ASCII（`VR == V`）與槓牌全形 `'杠'` 行為不變。
- **補齊 Narrow 鏡像對稱迴歸測試（`internal/tui/render_table_test.go`）**：
  - 擴充 `TestRenderTableCanvas_NarrowSymmetryAcrossBoxes` 驗證上家（左）與下家（右）副露括號在 Narrow UTF-8 模式下之精確字元座標與無縫接角，以及 Wide / ASCII 模式下坐標零偏移。

## Capabilities

### New Capabilities
<!-- 無新增獨立 capability，屬於既有打牌畫面鏡像對稱規格之缺陷修復 -->

### Modified Capabilities
- `tui/table-canvas`: 明定 Narrow UTF-8 模式下上家（欄 6–7）與下家（欄 50–51）副露括號須呈左右鏡像對稱且無縫銜接（上家採 `─┐`／` │`／`─┘`、下家採 `┌─`／`│ `／`└─`）。

## Impact

- 受影響套件與檔案：
  - `internal/tui/render_seats.go`
  - `internal/tui/render_table_test.go`
- 經全套件掃描確認 `renderLeftMeld` 為 `internal/tui/` 中唯一一處 `TR`/`BR` 誤配 `gs.V` 的位置；零外部相依變更、不影響任何遊戲規則或網路傳輸層。
