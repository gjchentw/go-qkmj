# Tasks

## 1. Web 閘道前端資產防呆測試（TDD RED）

- [x] 1.1 先於 `internal/adapter/web/gateway_test.go` 新增測試透過真實 HTTPS `GET /` 解析 `<script src="/dist/assets/*.js">` 並請求該 JS 資產，驗證包含 `requestMode` 定義且不含 `evanw/esbuild#4508` 降級未宣告變數缺陷（`void 0||(<id>={})`），執行 `GOWORK=off go test ./internal/adapter/web` 確認在 `go-kittyd v0.2.0` 下精準失敗（RED）

## 2. 升級 go-kittyd 至 v0.2.1（TDD GREEN）

- [x] 2.1 執行 `GOWORK=off go get github.com/gjchentw/go-kittyd@v0.2.1 && GOWORK=off go mod tidy` 更新 `go.mod` 與 `go.sum`（確認零 `replace` 指令），並執行 `make test-race` 與 `GOWORK=off make test-race` 驗證全套測試轉為綠燈（GREEN）

## 3. TeaTerminal ONLCR 輸出正規化（TDD RED -> GREEN）

- [x] 3.1 依 TDD 先於 `internal/adapter/web/bridge_test.go` 撰寫失敗測試驗證 `onlcrWriter`（單獨 `\n` 轉 `\r\n`、保留既有 `\r\n`、跨 chunk `\r`+`\n` 不重複、回傳原始 `len(p)`、無 `\n` 透傳、下層錯誤傳遞）與 `TeaTerminal` 實際輸出不含裸 `\n`，隨後於 `internal/adapter/web/bridge.go` 實作並執行 `make test-race` 驗證全套綠燈

## 4. 實機瀏覽器端對端視覺驗收與雙模式品質門檻

- [x] 4.1 以 `GOWORK=off go build` 編譯獨立 `qkmj` 並於本機啟動 TLS Web Gateway（`https://localhost:8443`），以 Headless Chrome 開啟驗證 Console 零 `ReferenceError` / `pageerror`、`/ws` 連線與 DECRPM 回覆正常，且視覺截圖與 DOM 緩衝區皆完整正確顯示 `go-qkmj` 登入畫面（框線、歡迎文字、節點名與 `請輸入帳號：` 提示列無錯位）
- [x] 4.2 執行完整驗證（`openspec validate upgrade-go-kittyd-v021 --strict`、`make check`、`make coverage-check`、`GOWORK=off make check`、`GOWORK=off make coverage-check`）並完成五軸程式碼審查（Correctness / Readability / Architecture / Security / Performance），確認零阻塞問題

## Workflow follow-up

- 待審閱確認後，同步 `adapter/web-gateway` 主規格（並同步更新其 `## Purpose` 敘述中的版本號）、歸檔 `upgrade-go-kittyd-v021`、commit 並 push 至 `origin/main`。
