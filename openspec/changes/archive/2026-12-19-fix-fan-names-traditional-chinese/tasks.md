# Tasks: `fix-fan-names-traditional-chinese`

- [x] 1. **RED：新增 6 個台型正體中文名稱斷言測試**
  - 於 `internal/rules/scoring_samples_test.go` 更新 `A05`、`A17`、`A18`、`A22`、`A23`、`A24`、`A43`、`C01` 測試案例名稱，並新增 `TestScore_TraditionalChineseFanNames` 明確驗證 `"槓上開花"`、`"搶槓"`、`"三槓子"`、`"四槓子"`、`"混全帶么"`、`"純全帶么"`。
  - 執行 `go test -run TestScore_TraditionalChineseFanNames ./internal/rules` 確認呈現 RED。
- [x] 2. **GREEN：修正 `internal/rules/scoring.go` 台型名稱**
  - 將 `"杠上開花"`、`"搶杠"`、`"四杠子"`、`"三杠子"`、`"純全帶麼"`、`"混全帶麼"` 更新為正體中文用字。
  - 執行 `make test-race` 確認全套測試通過。
- [x] 3. **品質閘門驗證**
  - 執行 `make check` 與 `GOWORK=off make check` 確認格式、vet、lint、覆蓋率（`>= 90%`）全數通過。
