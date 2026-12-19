# Tasks: `fix-duanyaojiu-fan-name`

- [x] 1. **RED：新增「斷么九」名稱斷言測試**
  - 更新 `internal/rules/scoring_samples_test.go`（`A05_斷么九`），明確驗證 `FanAllSimples` 回傳之 `Fan.Name == "斷么九"`。
  - 執行 `go test -run TestScoreHand_AllSimplesName ./internal/rules` 確認呈現 RED。
- [x] 2. **GREEN：修正 `internal/rules/scoring.go` 與規格用字**
  - 將 `internal/rules/scoring.go` 中 `"斷麼九"` 改為 `"斷么九"`。
  - 執行 `make test-race` 確認全套測試通過。
- [x] 3. **品質閘門驗證**
  - 執行 `make check` 與 `GOWORK=off make check` 確認格式、vet、lint、覆蓋率（`>= 90%`）全數通過。
