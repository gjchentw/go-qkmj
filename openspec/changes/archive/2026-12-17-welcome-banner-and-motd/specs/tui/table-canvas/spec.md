# Spec Delta

## ADDED Requirements

### Requirement: 精簡客觀之連線歡迎橫幅
`internal/tui` 的 `FormatWelcomeBanner(version, nodeName)` SHALL 僅輸出 2 行客觀連線歡迎訊息：第 1 行為 `連往 go-qkmj 節點 [<nodeName>]  (<version>)`，第 2 行為 `歡迎來到 go-qkmj — 台灣十六張麻將（QKMJ Remake）`。歡迎橫幅 MUST NOT 未經同意直接列名原版作者姓名，且每行於 `GlyphModeNarrow` 與 `GlyphModeWide` 下皆不超出 74 欄。

#### Scenario: 連線歡迎橫幅僅輸出精簡 2 行且不含原作者姓名
- **WHEN** `FormatWelcomeBanner("v1.2.3", "calm-otter")` 被呼叫並渲染至 80×24 大廳畫布
- **THEN** 回傳精確 2 行，包含 `calm-otter`、`v1.2.3` 與 `台灣十六張麻將（QKMJ Remake）`，不含原版作者姓名，且單行寬度皆小於等於 74 欄

### Requirement: 選配 MOTD 公告於歡迎橫幅下方顯示
`internal/tui` SHALL 提供 `WithMOTDProvider(fn func() []string)` 選項，於建立 `tui.Model` 時呼叫一次該提供者；當回傳至少一筆非空白內容時，系統 MUST 在歡迎橫幅下方插入一列分隔空白後依序附加各行 MOTD 訊息，並沿用既有的 74 欄顯示寬度自動換行與捲動機制。未設定提供者或回傳空切片時 MUST NOT 產生多餘空列。

#### Scenario: 注入 MOTD 提供者時於歡迎橫幅下方顯示公告且未注入時不留空列
- **WHEN** 建立 `tui.Model` 時注入回傳 `["※ 本站為開源重製作品，原始碼與 QKMJ 發展史：https://github.com/gjchentw/go-qkmj"]` 的 `WithMOTDProvider`；另建立一組未注入 `WithMOTDProvider` 的 `tui.Model`
- **THEN** 前者在大廳訊息區歡迎橫幅下方隔一空列顯示該公告並正常換行，後者僅顯示 2 行歡迎橫幅且無多餘空白列
