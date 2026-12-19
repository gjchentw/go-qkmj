# Tasks: `remove-discard-on-win`

- [x] 1. **RED：新增放槍胡牌移除牌河該張之測試**
  - 於 `internal/rules/turn_test.go` 新增測試，驗證先打出一張牌留在牌河、再打出放槍張由他家 `ClaimWin` 後，`eng.Discards()` 僅剩第一張牌而不含放槍張。
  - 執行 `go test -run TestTurnEngine_ClaimWinRemovesDiscardFromRiver ./internal/rules` 確認呈現 RED。
- [x] 2. **GREEN：於 `resolveDiscardClaim` 的 `ClaimWin` 呼叫 `popLastDiscard`**
  - 修改 `internal/rules/turn.go` 在 `case ClaimWin:` 呼叫 `e.popLastDiscard()`。
  - 執行 `make test-race` 確認全套測試通過。
- [x] 3. **品質閘門驗證**
  - 執行 `make check` 與 `GOWORK=off make check` 確認格式、vet、lint、覆蓋率（`>= 90%`）全數通過。
