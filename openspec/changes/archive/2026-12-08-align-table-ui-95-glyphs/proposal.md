# Proposal: 對齊 QKMJ 0.95 牌桌視覺字形與用字

## Why

經核對上游 `qkmj` repo 之 0.95p4 / 0.95p5 實機畫面快照（`riichi-*.txt`）與 2006 年實戰截圖，原版 QKMJ 0.95 在牌桌視覺上有三處明確不同於早期 0.94 fork：牌河（海底）框線四角改為圓角轉角 `╭`、`╮`、`╰`、`╯`（取代方格 `□`）、最近出牌框改用龜甲括號 `〔〕`（取代全形圓括號 `（）`），以及動作列與四家副露括號標記統一改用正字 `槓`（取代 `杠`）。目前 `go-qkmj` 已完成 0.95 立直六項動作列與四家立直棒，應一併對齊這三項 0.95 牌桌視覺細節，同時在 Narrow UTF-8 預設模式下讓牌河框四角達成無縫接角與左右鏡像對稱。

## What Changes

- **牌河框圓角轉角（`╭`、`╮`、`╰`、`╯`）**：
  - 將 `internal/tui` 之 `GlyphSet` 牌桌框四角由 `Corner` / `CornerR`（`□`）重構為四個具名轉角欄位 `TableTL`、`TableTR`、`TableBL`、`TableBR`，呈現 0.95 圓角牌河框：
    - **Narrow UTF-8（預設）**：`╭─`、`─╮`、`╰─`、`─╯`（精確 2 欄，豎線分別對齊欄 10 `│ ` 與欄 47 ` │`，四角無縫銜接橫線 `──` 且左右鏡像對稱）。
    - **Wide CJK**：`╭`、`╮`、`╰`、`╯`（全數納入 `isAmbiguousBoxRune`，於 Wide 模式下精確計為 2 欄）。
    - **Pure ASCII**：`++`（維持純 ASCII、座標零偏移）。
- **最近出牌框括號對齊 0.95**：
  - 列 16 最近出牌框由 `<稱謂>家打（<牌>）` 改為 `<稱謂>家打〔<牌>〕`（`U+3014`/`U+3015` 屬 East Asian Wide，於所有終端恆佔 2 欄、座標不變）。
- **動作列與四家副露括號「槓」字對齊 0.95**：
  - 六項動作列第 3 項由 `杠` 改為 `槓`（`無 吃 碰 槓 胡 聽`）。
  - 自家、對家、下家、上家之明槓／暗槓／加槓括號反白標記由 `杠` 改為 `槓`。
- **維持既有現代化選擇（不更動）**：
  - 保留 `go-qkmj` Narrow UTF-8 滿版牌背（`██`／`████`）、無色相容之反白「摸牌」提示、進桌預設 `ModePlay` 焦點，以及 `internal/rules/scoring.go` 既定台型名稱（不跨層改動規則引擎）。

## Capabilities

### New Capabilities

（無新增能力；皆屬既有 `tui` 能力之規格對齊。）

### Modified Capabilities

- `tui/tile-rendering`: 將牌河框四角字形由 `□` 更新為 0.95 圓角 `╭`、`╮`、`╰`、`╯`（涵蓋 Narrow UTF-8 無縫雙字配對 `╭─`/`─╮`/`╰─`/`─╯`、Wide CJK Ambiguous 2 欄與 Pure ASCII `++`）。
- `tui/table-canvas`: 更新打牌畫面牌河框圓角轉角、最近出牌框括號 `〔〕`、六項動作列與四家副露括號用字「槓」。
- `tui/shell-and-inputs`: 同步主動作列鍵位說明之用字（`無／吃／碰／槓／胡／聽`）。

## Impact

- **受影響套件**：僅限 `internal/tui`（`glyphs.go`、`render_table.go`、`render_seats.go` 及對應單元測試 `glyphs_test.go`、`render_table_test.go`），零跨層影響。
- **架構與相容性**：嚴格維持 `AGENTS.md` 分層不變量、`80×24` 座標與 `RowWidth == 78` 寬度不變量，且無色模式與三種 `GlyphMode` 皆向下相容。
