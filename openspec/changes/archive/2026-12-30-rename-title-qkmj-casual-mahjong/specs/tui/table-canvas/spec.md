## MODIFIED Requirements

### Requirement: 精簡客觀之連線歡迎橫幅
`internal/tui` 的 `FormatWelcomeBanner(version, nodeName)` SHALL 僅輸出 2 行客觀連線歡迎訊息：第 1 行為 `連往 go-qkmj 節點 [<nodeName>]  (<version>)`，第 2 行為 `歡迎來到 QKMJ 網路休閒麻將`。歡迎橫幅 MUST NOT 未經同意直接列名原版作者姓名，且每行於 `GlyphModeNarrow` 與 `GlyphModeWide` 下皆不超出 74 欄。

#### Scenario: 連線歡迎橫幅僅輸出精簡 2 行且不含原作者姓名
- **WHEN** `FormatWelcomeBanner("v1.2.3", "calm-otter")` 被呼叫並渲染至 80×24 大廳畫布
- **THEN** 回傳精確 2 行，包含 `calm-otter`、`v1.2.3` 與 `歡迎來到 QKMJ 網路休閒麻將`，不含原版作者姓名，且單行寬度皆小於等於 74 欄
