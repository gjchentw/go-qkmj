# Proposal

## Why

目前 `internal/adapter/web` 的 WebSocket 升級端點（`GET /` 與 `GET /ws`）預設強制執行嚴格的 Same-Origin 檢查（比對 `Origin` 標頭與 `r.Host` 並要求 `https` scheme）。然而 `go-qkmj` 的 Web 終端並未使用 Cookie 或瀏覽器自動攜帶之工作階段憑證（連線後一律於互動式 TUI 登入畫面顯式輸入帳密），不存在傳統 Cookie 型 CSWSH 風險；反之，預設卡 Same-Origin 會在反向代理（Nginx／Caddy／Cloudflare Tunnel／K8s Ingress／L7 Load Balancer）、連接埠轉發或外部前端嵌入部署時無端回傳 `403 Forbidden`，造成玩家無法建立 WSS 連線。

## What Changes

- **預設放行任意 Origin 升級 WSS**：
  - 修改 `internal/adapter/web/gateway.go` 的 `buildOriginChecker(allowedOrigins)`：當未設定任何 `allowedOrigins`（空切片或僅空白項目）時，回傳一律放行的檢查函式（`return true`），不再以 Same-Origin 阻擋 `GET /` 或 `GET /ws` 的 WebSocket 升級。
- **保留選配之 Origin 白名單（Opt-In）維持 100% 向後相容**：
  - 保留 `web.WithAllowedOrigins(...)`、`--web-allowed-origins` 與 `QKMJ_WEB_ALLOWED_ORIGINS` 介面；當運維人員明確提供非空白名單時，啟用來源白名單檢查（放行白名單相符之 `Origin`、同源 `https://<r.Host>` 及無 `Origin` 標頭之非瀏覽器客戶端，拒絕未列管之跨來源升級回傳 `403 Forbidden`），並更新 `cmd/qkmj` 旗標說明文字，清楚標示預設不限制 Origin、設定後才啟用白名單。
- **同步對齊規格與單元／端對端測試**：
  - 更新 `openspec/specs/adapter/web-gateway/spec.md` 與 `openspec/specs/architecture/spec.md`，使規格與「預設不卡 Same-Origin、選配白名單主動收緊」行為一致。
  - 更新 `internal/adapter/web/gateway_test.go`（涵蓋預設跨來源 `Origin` 放行、以及顯式 `WithAllowedOrigins` 白名單放行與拒絕 `403` 兩大路徑）。

## Capabilities

### New Capabilities

（無新增獨立 capability；本變更調整既有 Web 閘道與架構安全基線規格。）

### Modified Capabilities

- `adapter/web-gateway`:
  - 調整「Same-Origin CSWSH 防護與外部 L7 代理白名單」需求：WSS 升級入口（`/` 與 `/ws`）預設不阻擋跨來源 `Origin`；僅當明確設定 `WithAllowedOrigins` 時啟用來源白名單檢查並拒絕未授權來源（`403 Forbidden`）。
- `architecture`:
  - 調整「安全基線與外部輸入邊界驗證」需求：對齊 Web 終端機不依賴 Cookie／自動憑證之實際威脅模型，WSS 入口預設不卡同源限制並提供選配來源白名單。

## Impact

- **受影響程式碼**：
  - `internal/adapter/web/gateway.go`、`internal/adapter/web/gateway_test.go`
  - `cmd/qkmj/main.go`（更新 `--web-allowed-origins` flag 說明文字；不破壞既有 CLI 參數與環境變數名稱）
- **API / CLI 影響**：
  - 完全向後相容：`web.WithAllowedOrigins`、`--web-allowed-origins` 與 `QKMJ_WEB_ALLOWED_ORIGINS` 均維持既有簽章與名稱，僅變更未設定時之預設行為為放行任意 `Origin`。
  - 不影響 `go-kittyd`（`go-kittyd` 已提供 `Config.CheckOrigin` 覆寫介面）、`internal/rules`、`internal/table`、`internal/lobby`、`internal/store` 或 `internal/tui`。
- **依賴影響**：無新增任何外部依賴。
