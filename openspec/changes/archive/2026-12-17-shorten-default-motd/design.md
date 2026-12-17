# Design

## Context

`motd.txt` 目前為單行，超過大廳訊息區 74 欄寬度上限，導致 `https://github.com/gjchentw/go-qkmj` 在終端內被自動折行切斷（動機見 `proposal.md - Why`）。

## Goals / Non-Goals

**Goals:**
- 將預設 `motd.txt` 精簡並拆分為兩行，使第 1 行（約 41 欄）與第 2 行網址（35 欄）在 `GlyphModeNarrow` 與 `GlyphModeWide` 下皆不折行。
- 以單元測試鎖定預設 `motd.txt` 的行數與 74 欄寬度不變量。

**Non-Goals:**
- 不修改 `FormatWelcomeBanner`、`newFileMOTDProvider` 邏輯或 CLI 旗標。

## Decisions

- **預設 `motd.txt` 定稿內容**：
  ```text
  ※ 本站為重製 QKMJ，原始碼與 QKMJ 發展史：
  https://github.com/gjchentw/go-qkmj
  ```
- **驗證方式**：於 `cmd/qkmj/main_test.go` 直接讀取 `../../motd.txt`，驗證 `newFileMOTDProvider` 回傳精確兩行，並以 `tui.StringDisplayWidth` 檢查 `GlyphModeNarrow` 與 `GlyphModeWide` 寬度皆 `<= tui.LobbyMsgW`（74 欄）。

## Risks / Trade-offs

- 無風險；僅更新靜態純文字檔並補上寬度保護測試。
