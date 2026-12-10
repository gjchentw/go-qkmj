# Spec Delta

## MODIFIED Requirements

### Requirement: Same-Origin CSWSH 防護與外部 L7 代理白名單
`web.Gateway` 預設 MUST NOT 於 WebSocket 升級入口（`GET /` 與 `GET /ws`）強制阻擋跨來源 `Origin`（未設定 `WithAllowedOrigins` 或僅含空白項目時，允許任意 `Origin` 升級連線），以相容反向代理、L7 Load Balancer、Tunnel 與跨網域前端部署。若呼叫端明確設定非空之 `WithAllowedOrigins(origins)`，則 SHALL 啟用來源白名單驗證，僅放行白名單內來源、同源 `https://<Host>` 與無 `Origin` 標頭之非瀏覽器客戶端，並以 `403 Forbidden` 拒絕其餘跨站升級請求。

#### Scenario: 預設未設定白名單時不卡同源限制，跨來源皆可升級連線
- **WHEN** `web.Gateway` 未設定 `WithAllowedOrigins`（或僅傳入空白字串），且來自不同網域（如 `https://any-frontend.example`）或無 `Origin` 標頭的客戶端嘗試升級 `GET /` 與 `GET /ws`
- **THEN** 閘道層直接放行 WebSocket 升級並建立獨立 TUI 會話，不回傳 `403 Forbidden`

#### Scenario: 跨站 WebSocket 升級被拒絕且白名單來源放行
- **WHEN** `web.Gateway` 明確設定 `WithAllowedOrigins("https://play.qkmj.example")`，來自未列入白名單之 `https://evil.example` 嘗試升級 `/` 或 `/ws`，以及來自已列入白名單的 `https://play.qkmj.example` 或同源 `https://<Host>` 嘗試升級
- **THEN** `evil.example` 收到 `403 Forbidden` 且不建立 TUI 會話；白名單來源與同源請求皆成功升級連線
