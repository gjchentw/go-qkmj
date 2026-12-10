# Design

## Context

`internal/adapter/web/gateway.go` 透過 `go-kittyd` 的 `kittyd.Config.CheckOrigin` 傳入 `buildOriginChecker(cfg.allowedOrigins)` 控制 `GET /` 與 `GET /ws` 的 WebSocket 升級來源檢查。當 `CheckOrigin == nil` 時，`gorilla/websocket` 內部仍會執行嚴格 Same-Origin 比對；因此即使在 `go-qkmj` 端不設白名單，過去也必須透過 `buildOriginChecker` 覆寫。目前 `buildOriginChecker` 無論 `allowedOrigins` 是否為空，都會拒絕任何 `Origin` 非 `https://<r.Host>` 且未列於 `allowedSet` 的升級請求（詳見 [proposal.md](proposal.md)）。

## Goals / Non-Goals

**Goals:**
- 在預設組態（未設定 `WithAllowedOrigins` / `--web-allowed-origins` / `QKMJ_WEB_ALLOWED_ORIGINS`）下，`web.Gateway` 永遠向 `go-kittyd` 提供 `CheckOrigin: func(*http.Request) bool { return true }`，徹底解除 Same-Origin 卡關。
- 保留 `WithAllowedOrigins`、`--web-allowed-origins` 與 `QKMJ_WEB_ALLOWED_ORIGINS` 作為選配之 Opt-In 來源白名單，維持 100% API 與 CLI 向後相容。
- 維持既有的連線數上限（`MaxSessions` → `503`）、強制 TLS 1.2+、有界背壓隔離、Ping/Pong Keepalive 與 TUI 顯式帳密登入安全邊界。

**Non-Goals:**
- 不修改上游 `go-kittyd`（`kittyd.Config.CheckOrigin` 已原生支援自訂檢查函式，且函式庫層預設維持安全 Same-Origin）。
- 不移除 `--web-allowed-origins`、`QKMJ_WEB_ALLOWED_ORIGINS` 或 `web.WithAllowedOrigins`。
- 不引入瀏覽器 Cookie 認證或 HTTP 自動工作階段憑證。

## Decisions

### Decision 1：`buildOriginChecker` 依是否設定非空白名單分流

- **作法**：
  - 在 `buildOriginChecker(allowedOrigins []string) func(*http.Request) bool` 中先正規化收集 `allowedSet`（忽略空白字串，並對具 `scheme://host` 的項目正規化為小寫 `scheme://host`）。
  - 若 `len(allowedSet) == 0`（預設未設定，或僅傳入空白字串）：直接回傳 `func(*http.Request) bool { return true }`，放行任意 `Origin`（含跨網域、反向代理改寫 `Host`、HTTP/HTTPS 來源與無 `Origin` 標頭之非瀏覽器 WSS 客戶端）。
  - 若 `len(allowedSet) > 0`（運維明確啟用白名單）：維持既有精確白名單邏輯——放行無 `Origin` 標頭、`https://<r.Host>` 同源（不分大小寫）或命中 `allowedSet` 之 `Origin`，拒絕格式錯誤或未列管來源（回傳 `false` → `gorilla/websocket` 回應 `403 Forbidden`）。
- **考量過的替代方案**：
  - *傳入 `CheckOrigin: nil` 給 `go-kittyd`*：錯誤！`gorilla/websocket` 在 `CheckOrigin == nil` 時會啟用內建 `checkSameOrigin`，反而繼續卡 Same-Origin；因此必須顯式回傳 `func(*http.Request) bool { return true }`。
  - *完全刪除 `WithAllowedOrigins` 與 `--web-allowed-origins`*：屬破壞性變更，若既有部署環境或 K8s manifest 已傳入 `--web-allowed-origins` 將導致啟動失敗；且保留 Opt-In 白名單可在未來有特定私網鎖定需求時零成本啟用。

## Risks / Trade-offs

- **[Risk] 若未來引入瀏覽器 Cookie 自動登入，開放跨來源 Origin 將產生 CSWSH 風險** → **Mitigation**：於 `architecture` 規格與程式碼註解明文記載「放行任意 Origin 之前提為 Web 終端完全不依賴 Cookie／瀏覽器自動憑證，且連線後一律進入未認證 TUI 登入提示」；另 `MaxSessions` 上限與背壓驅逐仍持續防範連線耗盡濫用。
- **[Risk] 既有整合測試 `TestGateway_HTTPSFallbackRootUpgradeWSSAliasOriginCSWSHAndShutdown` 原本將預設行為與白名單測試寫在一起** → **Mitigation**：於 `internal/adapter/web/gateway_test.go` 明確拆分／涵蓋「預設無白名單放行跨來源 `https://cross-origin.example` 升級 `/` 與 `/ws`」以及「顯式 `WithAllowedOrigins` 拒絕未授權來源 `403` 且放行白名單與同源」兩組測試案例。
