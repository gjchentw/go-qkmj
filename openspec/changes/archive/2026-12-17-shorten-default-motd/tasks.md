# Tasks

## 1. 精簡預設 `motd.txt` 與 74 欄寬度保護（TDD）

- [x] 1.1 [RED] 於 `cmd/qkmj/main_test.go` 新增測試，透過 `newFileMOTDProvider("../../motd.txt", ...)` 驗證預設 `motd.txt` 精確為兩行（`※ 本站為重製 QKMJ，原始碼與 QKMJ 發展史：` 與 `https://github.com/gjchentw/go-qkmj`），且每行於 `GlyphModeNarrow` 與 `GlyphModeWide` 下皆 `<= tui.LobbyMsgW`（74 欄）；執行 `go test ./cmd/qkmj` 確認失敗。
- [x] 1.2 [GREEN] 更新根目錄 `motd.txt` 為精簡兩行；執行 `make test-race` 確認全套件綠燈。

## 2. Pre-Archive 品質閘門與審查

- [x] 2.1 執行 `make check` 與 `GOWORK=off make check`，確認全數通過且 `go.mod` 無本機 `replace` 指令。
- [x] 2.2 對完整 `git diff` 執行 `code-review-and-quality` 五軸審查，確認無 Critical／High 問題。

## Workflow follow-up

- 審查通過後執行 `openspec archive shorten-default-motd --yes`，提交並推送至遠端。
