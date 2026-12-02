# Tasks

## 1. 依賴導入與 Store 伺服器金鑰持久化

- [x] 1.1 於 `go.mod` 引入 `charm.land/wish/v2`、`github.com/gin-gonic/gin`、`github.com/ginmills/ginmill`、`github.com/gjchentw/go-kittyd v0.2.0` 與 `github.com/gorilla/websocket`（絕不加入本地 `replace`），以 `go doc` 確認 v2 API 簽章並驗證 `GOWORK=off go test -race -count=1 ./...` 通過
- [x] 1.2 以 TDD 新增 `internal/store/migrations/002_server_keys.sql`、`internal/store/server_keys.go` 與 `internal/store/server_keys_test.go`（實作 SQLite 與 `rqlite` 雙後端語意化原子 `GetOrCreateServerKey`，含多執行緒／多實例併發首次啟動回傳一致金鑰與邊界驗證測試）；驗證 `go test -race -count=1 ./internal/store` 通過

## 2. SSH 終端閘道（`internal/adapter/ssh`）

- [x] 2.1 以 TDD 建立 `internal/adapter/ssh/keys.go`、`internal/adapter/ssh/gateway.go` 與 `internal/adapter/ssh/gateway_test.go`（Ed25519 PEM 產生／解析／`SHA256:...` 指紋計算、`wish/v2` + `wish/v2/bubbletea` + `activeterm` 伺服器、免 OS 驗證直連 TUI 登入、拒絕非 PTY 連線、最大會話上限、Panic 隔離、同 PEM 重啟指紋一致與真實 SSH 客戶端握手／視窗調整／優雅關機測試）；驗證 `go test -race -count=1 ./internal/adapter/ssh` 通過

## 3. Web 終端閘道與 Bounded In-Process 橋接（`internal/adapter/web`）

- [x] 3.1 以 TDD 建立 `internal/adapter/web/tls.go`、`internal/adapter/web/bridge.go` 與 `internal/adapter/web/bridge_test.go`（永遠強制 TLS：支援正式 cert/key 與記憶體自動自簽 ECDSA P-256 憑證含 SANs 與 SHA-256 指紋；實作 Bounded In-Process `kittyd.Terminal` 橋接 `bubbletea/v2`：顯式 TrueColor、80×24 初始尺寸、Resize 邊界與首次時序保護、有界輸出背壓斷線、`sync.Once` 雙向協調關閉與 Panic 隔離）；驗證 `go test -race -count=1 ./internal/adapter/web` 通過
- [x] 3.2 以 TDD 建立 `internal/adapter/web/gateway.go` 與 `internal/adapter/web/gateway_test.go`（`gin` + `ginmill` + `go-kittyd v0.2.0` 路由：`GET /` Protocol Upgrade 分流至 `kittyd.WS` 或 Fallback 直接回傳 `index.html`、`GET /ws` 相容別名、`GET /dist/*filepath`、`GET /healthz`、Same-Origin CSWSH 防護與 `AllowedOrigins` 白名單、HTTPS/WSS 真實端對端測試與優雅關機）；驗證 `go test -race -count=1 ./internal/adapter/web` 通過

## 4. `cmd/qkmj` 完整組裝、跨入口同桌整合、容器配置與品質閘門

- [x] 4.1 以 TDD 更新 `cmd/qkmj/main.go`、`cmd/qkmj/main_test.go` 與 `cmd/qkmj/arch_test.go`（新增 `--ssh-addr`/`--ssh-host-key-path`/`--web-addr`/`--web-tls-cert`/`--web-tls-key`/`--web-tls-hosts`/`--web-allowed-origins` 旗標與環境變數、Store 預設／檔案覆寫解析 SSH 主機金鑰、同時啟動 SSH/Web/Health 並實作嚴格關機順序 `Gateways -> Lobby -> Store`、補齊 SSH＋Web 玩家跨入口同桌互動整合測試與 `arch_test.go` 對 `adapter/ssh` 及 `adapter/web` 的強制檢查），同步更新 `Dockerfile` 與 `compose.yaml`；驗證 `go test -race -count=1 ./...` 通過
- [x] 4.2 執行完整預封存品質閘門（`make check`、`make coverage-check` `>= 90.0%`、`GOWORK=off make check`、`GOWORK=off make coverage-check`、`CGO_ENABLED=0 GOWORK=off go build -o /dev/null ./cmd/qkmj`、`docker compose config --quiet`、`openspec validate add-ssh-web-gateways`）與 5-axes 審查（Correctness / Readability / Architecture / Security / Performance），修畢所有阻斷項目後回報

## Workflow follow-up

- 完成實作、驗證與 5-axes 審查後，同步至 `openspec/specs/store/persistence-backends/spec.md`、`openspec/specs/adapter/ssh-gateway/spec.md`、`openspec/specs/adapter/web-gateway/spec.md` 與 `openspec/specs/adapter/node-runtime/spec.md`，並封存 `add-ssh-web-gateways`。
