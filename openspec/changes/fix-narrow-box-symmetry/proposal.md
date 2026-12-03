# Proposal

## Why

在預設的 Narrow UTF-8 終端機模式下，目前所有右側封閉框線（`│ `、`┐ `、`┘ `、`┤ `、`□ `）皆將線條置於 2 欄邏輯格的左半側、空白置於右半側，導致兩項明顯的視覺不對稱：
1. 右下角羅盤左側為 `┌─`／`└─`（含連接短橫），右側為 `┐ `／`┘ `（缺短橫且未對齊右家字寬），左右不對稱。
2. 大廳與打牌畫面的右外牆落在欄 76、欄 77 被浪費在框外，造成打牌右欄內寬僅有奇數 19 欄（欄 57–75）：羅盤左側留白 7 欄、右側僅 6 欄，右側計時（達 10 分鐘）、莊家「莊」、剩餘「張」、右側子框與中央牌河框皆出現左空 1 格、右貼牆的偏移。

透過將 Narrow UTF-8 模式的右側封閉框線改為右靠 2 欄字形（`" │"`、`"─┐"`、`"─┘"`、`"─┤"`、`" □"`），可在完全維持 `80×24`（`FrameCols = 78`）與 `Wide`/`ASCII` 模式零改動的前提下，讓視覺外框向右延伸 1 半形格（至欄 77），使羅盤、四家計時、右側子框、動作列、玩家名單、中央牌河框與大廳外框一次達成精準鏡像對稱。

## What Changes

- 於 `internal/tui` 的 `GlyphSet` 新增右牆封閉字形欄位 `VR` 與右角封閉字形欄位 `CornerR`。
- 調整 `GlyphModeNarrow`（預設模式）的右側封閉字形為右靠對稱配對：`VR = " │"`、`TR = "─┐"`、`BR = "─┘"`、`RT = "─┤"`、`CornerR = " □"`；`GlyphModeWide` 與 `GlyphModeASCII` 維持既有雙欄對稱字形不變。
- 更新大廳外框（`RenderLobbyCanvas`）、打牌外框（`drawTableFrame`）、中央牌河框（`drawTableBox`）、右側子框（`drawRightSubBoxFrame`）與右下羅盤（`renderCompassAndTimers`）之右側封閉邊改用 `VR`／`CornerR`／`TR`／`BR`／`RT`。
- 補齊窄寬字元鏡像對稱與各區塊左右留白等距之單元測試。

## Capabilities

### New Capabilities
（無）

### Modified Capabilities
- `tui/tile-rendering`: 更新 Narrow UTF-8 預設模式的右側封閉字形（`VR = " │"`、`TR = "─┐"`、`BR = "─┘"`、`RT = "─┤"`、`CornerR = " □"`），明確區分左側／中線與右側封閉框線對齊規則，維持 78 欄邏輯寬度與 `Wide`/`ASCII` 零偏移。
- `tui/table-canvas`: 更新大廳外框、打牌外框、中央牌河框、右側子框與右下羅盤在 Narrow UTF-8 下的右封閉邊對齊契約，確保右欄內寬為偶數 20 欄且羅盤、計時、花牌與子框呈鏡像對稱。

## Impact

- 影響套件：`internal/tui`（`glyphs.go`、`render_lobby.go`、`render_table.go` 及對應測試）。
- 零外部相依變動、`ScreenCols = 80`／`ScreenRows = 24`／`FrameCols = 78` 不變量維持不變，核心層（`rules`/`store`/`table`/`bot`/`lobby`）與閘道層（`adapter/*`）不受影響。
