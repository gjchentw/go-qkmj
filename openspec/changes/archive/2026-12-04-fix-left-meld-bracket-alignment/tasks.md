# Tasks

## 1. `internal/tui`：修正上家副露右括號對齊並補齊鏡像對稱測試

- [x] 1.1 （TDD RED → GREEN）於 `internal/tui/render_table_test.go` 的 `TestRenderTableCanvas_NarrowSymmetryAcrossBoxes` 補上上家（欄 6–7 應為 `─┐` / ` │` / `─┘`）與下家（欄 50–51 應為 `┌─` / `│ ` / `└─`）非槓副露括號鏡像對稱斷言（先確認 RED 失敗）；將 `internal/tui/render_seats.go` 中 `renderLeftMeld` 非槓中段由 `gs.V` 改為 `gs.VR`，執行 `make test-race` 通過。

## 2. 全域品質閘門與 5 軸程式碼審查

- [x] 2.1 執行 `openspec validate fix-left-meld-bracket-alignment --strict`、`make check`、`make coverage-check`（總覆蓋率 >= 90%）、`GOWORK=off make check`、`GOWORK=off make coverage-check` 全部通過，並依 `code-review-and-quality` 完成完整 `git diff` 5 軸審查（0 Critical / 0 High），確認無 `go.mod` 本機 `replace`。

## Workflow follow-up

- 待使用者審核實作完成後，依序執行 spec 同步、變更歸檔、提交與推送。
