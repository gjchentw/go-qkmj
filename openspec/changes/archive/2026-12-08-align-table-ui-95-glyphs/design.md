# Design: 對齊 QKMJ 0.95 牌桌視覺字形與用字

## Context

`go-qkmj` 的牌桌畫面先前沿用 0.94 fork（`qkmjclient/screen.c`）的部分字形與用字：牌河框四角為 `□`、最近出牌框為 `（）`、動作列與副露槓標記為 `杠`。在 `align-riichi-95-ux-and-rules` 對齊 0.95 六項動作列與立直棒後，進一步比對上游 0.95p5 實機擷取快照（`riichi-101`、`riichi-110`、`riichi-301`、`riichi-113`）確認原版 0.95 全面採用圓角牌河框 `╭╮╰╯`、龜甲括號 `〔〕` 與正字 `槓`。本變更純粹侷限於 `internal/tui` 渲染層，不觸及 `internal/rules`、`internal/table` 或任何傳輸協定。

## Goals / Non-Goals

**Goals:**
- 將牌河框四角對齊 0.95 圓角 `╭`、`╮`、`╰`、`╯`，並在 Narrow UTF-8、Wide CJK、Pure ASCII 三種寬度模式下皆嚴格維持 2 欄邏輯格與 `RowWidth == 78`。
- 將最近出牌框括號由 `（）` 對齊為 0.95 `〔〕`。
- 將六項動作列與四家副露括號之槓標記由 `杠` 統一對齊為 0.95 `槓`。

**Non-Goals:**
- 不修改 `internal/rules/scoring.go` 之既有台型名稱（避免牽動計台規則規格與外部測試契約）。
- 不更動 Narrow UTF-8 滿版牌背（`██`／`████`）、反白「摸牌」徽章或進桌預設 `ModePlay` 焦點。

## Decisions

### D1. `GlyphSet` 以四個具名圓角欄位取代 `Corner` / `CornerR`
- **選擇**：將 [`GlyphSet`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/glyphs.go) 的 `Corner` / `CornerR` 替換為 `TableTL`、`TableTR`、`TableBL`、`TableBR`：
  - **Narrow UTF-8（預設）**：`TableTL: "╭─"`、`TableTR: "─╮"`、`TableBL: "╰─"`、`TableBR: "─╯"`。
    - 座標 `(4,10)` 寫 `╭─`（`╭` 在欄 10 正對欄 10 `│ `、`─` 在欄 11 無縫接 `(4,12)` `──`）；
    - 座標 `(4,46)` 寫 `─╮`（`─` 在欄 46 無縫接 `(4,44)` `──`、`╮` 在欄 47 正對欄 47 ` │`）；
    - `(13,10)` 與 `(13,46)` 同理呈完全鏡像對稱。
  - **Wide CJK**：`TableTL: "╭"`、`TableTR: "╮"`、`TableBL: "╰"`、`TableBR: "╯"`；於 `isAmbiguousBoxRune` 納入 `'╭', '╮', '╰', '╯'`（保留 `'□'` 以相容一般文字寬度判斷）。
  - **Pure ASCII**：四者皆為 `"++"`（與 `TL`/`TR`/`BL`/`BR` 一致，不含任何 Unicode 框線字元）。
- **理由**：相較於上下共用 `Corner`/`CornerR`，四個獨立欄位直接讓非法（上下顛倒）字形在型別層級不可表達，並消除方格 `□` 與相鄰框線間的斷點。

### D2. 最近出牌框改採全形龜甲括號 `〔` / `〕`
- **選擇**：[`renderRightSubBox`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/render_table.go) 將 `rel+"家打（"` / `"）"` 更新為 `rel+"家打〔"` / `"〕"`。
- **驗證**：`〔`（`U+3014`）與 `〕`（`U+3015`）之 Unicode East Asian Width 均為 `W`（Wide，非 Ambiguous），於所有終端與 `DisplayWidth` 下恆佔 2 欄，因此 `(16, 60..73)` 座標與右框 `(16, 74)` 維持完全不變。

### D3. 動作列與四家副露括號統一使用「槓」（`U+69D3`）
- **選擇**：
  - [`renderActionBar`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/render_table.go)：`labels := [6]string{"無", "吃", "碰", "槓", "胡", "聽"}`。
  - [`renderSelfMeld`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/render_seats.go)、[`renderTopMeld`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/render_seats.go)、[`renderRightMeld`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/render_seats.go)、[`renderLeftMeld`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/render_seats.go)：反白槓標記 `'杠'` 改為 `'槓'`（抽共用常數 `const kongMarkRune = '槓'` 消除四處重複字面值）。
- **理由**：對齊 0.95p5 快照（`riichi-301` `└槓┘` 與 `riichi-101` `無 吃 碰 槓 胡 聽`）與 2006 PTT 實戰畫面，且 `槓` 同為 East Asian Wide（2 欄），完全不影響任何座標。

## Risks / Trade-offs

- **既有測試字串斷言**：`internal/tui/glyphs_test.go` 與 `internal/tui/render_table_test.go` 有數處直接斷言 `'□'`、`'杠'` 與 `"對家打（七索）"`，須於 TDD 流程中同步更新並補齊三模式圓角無縫接角與四家 `'槓'` 標記覆蓋。
- **終端字型相容性**：極少數古舊字型若缺 `╭╮╰╯` 可切換既有 Pure ASCII 模式（`++`）作為無損降級方案。
