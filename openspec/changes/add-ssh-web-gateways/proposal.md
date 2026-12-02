# Proposal

## Why

`go-qkmj` 的純規則引擎、儲存層、牌桌與大廳 Actor 及 Bubble Tea v2 伺服器端 TUI 皆已完成並封存，但目前僅能透過本機 `--local-tui` 單機試玩，尚無法供遠端玩家經由 SSH 終端機或現代瀏覽器同時連線同桌對局。為完成 `architecture` 總綱的最後一層入口域（`adapter/*`），需要建立薄型 SSH 與 Web 終端閘道，並確保 SSH 主機金鑰指紋（fingerprint）於容器重啟與多節點部署間持久化一致，同時讓 Web 入口永遠提供 TLS（預設自動自簽憑證供本機測試與外部 L7 Load Balancer 反向代理）且在 `/` 路徑以 Protocol Upgrade 共用 `https://` 與 `wss://`。

## What Changes

- **持久化伺服器金鑰儲存（`internal/store`）**：新增版本化 Migration（`002_server_keys.sql`）建立 `server_keys` 資料表，並提供語意化原子方法 `GetOrCreateServerKey`（同時支援 SQLite 與 `rqlite`），使 SSH Ed25519 主機金鑰於無狀態容器與 HA 多節點間持久共享同一 fingerprint。
- **SSH 終端閘道（`internal/adapter/ssh`）**：基於 `charm.land/wish/v2` 建立薄型 SSH 閘道（支援 `WithHostKeyPEM` 注入自 Store 或檔案載入之 Ed25519 金鑰並印出 SHA-256 fingerprint），免 OS 帳號／金鑰驗證即可進入 TUI 登入流程，內建 PTY 分配、視窗尺寸同步、連線上限與單一會話 Panic 隔離，零 `os/exec`。
- **Web 終端閘道（`internal/adapter/web`）**：基於 `gin`、`ginmill` 與 `github.com/gjchentw/go-kittyd v0.2.0` 建立薄型 HTTPS/WSS 閘道與 Bounded In-Process `kittyd.Terminal` 橋接層（有界輸出背壓斷線保護、顯式 TrueColor 與 80×24 初始尺寸注入、首次 Resize 時序保護、`sync.Once` 雙向協調關閉、Panic 隔離）。
  - **永遠強制 TLS**：支援 `--web-tls-cert`/`--web-tls-key` 載入正式憑證；未指定時自動於記憶體產生含 `localhost`/`127.0.0.1`/`::1`（與可選額外主機 SAN）的自簽 ECDSA P-256 憑證，支援本機測試及外部 L7 Load Balancer 以 `https://` 反向代理連入。
  - **根路徑 `/` Protocol Upgrade 分流與相容路由**：`GET /` 偵測 `Upgrade: websocket` 即升級轉交 `kittyd.WS`，一般瀏覽器 HTTP 請求則直接回傳 `go-kittyd` 內嵌 `index.html`（不重導向）；同時保留 `GET /ws` 相容 `go-kittyd v0.2.0` 內建前端、`/dist/*filepath` 提供靜態資產與 `Sarasa Fixed TC` 字體，並預設啟用 Same-Origin CSWSH 防護（可選 `--web-allowed-origins` 白名單供 L7 代理設定）。
- **節點執行期組裝與容器配置（`cmd/qkmj`、`Dockerfile`、`compose.yaml`）**：將 SSH（預設 `:2222`）、Web HTTPS/WSS（預設 `:8443`）與獨立明文健康檢查（預設 `:8081`，同時於 Web 路由暴露 `/healthz`）整合至 `cmd/qkmj` Composition Root，實作嚴格關機順序（`SSH/Web/Health → Lobby → Store`），更新 `Dockerfile` 與 `compose.yaml` 暴露埠號與環境變數，並驗證跨入口（SSH＋Web 同桌）整合與分層依賴邊界。

## Capabilities

### New Capabilities
- `adapter/ssh-gateway`: 基於 `charm.land/wish/v2` 之薄型 SSH 終端閘道、Ed25519 持久化指紋注入、PTY/Resize 橋接、會話上限與單一會話 Panic 隔離。
- `adapter/web-gateway`: 基於 `gin` + `ginmill` + `go-kittyd v0.2.0` 之永遠強制 TLS（正式憑證或自動自簽）Web 終端閘道、`GET /` Protocol Upgrade 分流與 `index.html` Fallback、Same-Origin CSWSH 防護，以及 Bounded In-Process `kittyd.Terminal` 雙向協調橋接。
- `adapter/node-runtime`: `cmd/qkmj` 伺服器完整 Composition Root（SSH + Web + Health + Lobby + Store + Bot）、CLI／環境變數組態、SSH 主機金鑰 Store 預設與檔案覆寫解析、嚴格優雅關機順序，以及容器／Compose 埠號與部署配置。

### Modified Capabilities
- `store/persistence-backends`: 新增 `002_server_keys.sql` Migration 與語意化原子方法 `GetOrCreateServerKey`，支援於 SQLite 與 `rqlite` 持久儲存並多節點共享伺服器金鑰（例如 SSH Ed25519 主機金鑰）。

## Impact

- **新增外部 Go 模組依賴（`go.mod`）**：`charm.land/wish/v2`、`github.com/gin-gonic/gin`、`github.com/ginmills/ginmill`、`github.com/gjchentw/go-kittyd v0.2.0`、`github.com/gorilla/websocket`（皆走公開模組版本，絕不提交本地 `replace`）。
- **新增套件與檔案**：`internal/adapter/ssh/*`、`internal/adapter/web/*`、`internal/store/migrations/002_server_keys.sql`、`internal/store/server_keys.go`。
- **調整既有檔案**：`cmd/qkmj/main.go`、`cmd/qkmj/main_test.go`、`cmd/qkmj/arch_test.go`（加入 `adapter/ssh` 與 `adapter/web` 必要套件驗證）、`Dockerfile`、`compose.yaml`。
- **無既有破壞性變更**：既有 `--local-tui`、`--version`、`--health-addr` 與核心五層（`rules`/`store`/`table`/`bot`/`lobby`）契約維持完全相容。
