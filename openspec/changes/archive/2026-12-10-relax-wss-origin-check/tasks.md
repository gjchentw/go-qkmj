# Tasks

## 1. Web Gateway 解除預設 Same-Origin 限制（`internal/adapter/web` 與 `cmd/qkmj`）

- [x] 1.1 （RED → GREEN）更新 `internal/adapter/web/gateway.go` 之 `buildOriginChecker` 與 `WithAllowedOrigins` 註解：當正規化後之 `allowedSet` 為空（預設未設定或僅含空白字串）時，直接回傳一律放行之 `func(*http.Request) bool { return true }`；當明確提供非空白名單時維持白名單與同源檢查並拒絕未列管跨來源（`403`）。同步於 `internal/adapter/web/gateway_test.go` 擴充單元測試與真實 WSS 端對端測試（驗證預設 `NewGateway` 允許跨來源 `Origin` 升級 `/` 與 `/ws`；顯式 `WithAllowedOrigins` 仍以 `403` 拒絕未列管來源並放行白名單與同源），執行 `go test -race -count=1 ./internal/adapter/web/...` 通過。
- [x] 1.2 更新 `cmd/qkmj/main.go` 中 `--web-allowed-origins` 旗標說明文字，明確標示「預設允許任意 Origin 升級 WebSocket，設定非空白名單時才啟用來源限制」，執行 `make test-race` 通過。

## 2. 全專案品質驗證與審查

- [x] 2.1 執行 `make check`、`make coverage-check`、`GOWORK=off make check` 與架構邊界檢查，確認覆蓋率達標、零 lint 問題且無反向依賴。
- [x] 2.2 對完整 `git diff` 執行 `code-review-and-quality` 五軸審查並解決所有 Critical / High 項目。

## Workflow follow-up

- 審查與品質門檻皆通過後，使用 `openspec-archive-change` 同步主規格並歸檔本變更。
