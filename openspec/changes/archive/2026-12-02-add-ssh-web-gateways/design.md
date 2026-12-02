# Design

## Context

`go-qkmj` 的 `rules`、`store`、`table`、`bot`、`lobby`、`tui` 六層已完成並封存，且 `cmd/qkmj/arch_test.go` 已定義 `internal/adapter/ssh` 與 `internal/adapter/web` 的單向依賴邊界（僅可匯入 `rules`/`table`/`lobby`/`tui`，禁止匯入 `internal/store` 或 `os/exec`）。本設計說明如何落實 `proposal.md` 的四項交付：持久化 SSH 主機金鑰儲存、`wish/v2` SSH 閘道、永遠強制 TLS 的 `go-kittyd` Web 閘道（含 `/` Protocol Upgrade 分流），以及 `cmd/qkmj` Composition Root 整合。

## Goals / Non-Goals

**Goals:**
- 讓 SSH（`:2222`）與 Web HTTPS/WSS（`:8443`）在同一進程內驅動完全相同的 `internal/tui`（`bubbletea/v2`），零 `os/exec` 子行程。
- 透過 `internal/store` 持久化 Ed25519 SSH 主機金鑰（可選 `--ssh-host-key-path` 覆寫），讓 stateless distroless 容器與 `rqlite` HA 多節點共享一致的 SSH fingerprint。
- Web 閘道永遠以 TLS 提供服務（未提供 cert/key 時自動於記憶體產生自簽 ECDSA P-256 憑證），且於 `GET /` 以 Protocol Upgrade 分流 `wss://` 與 `https://`（同時保留 `GET /ws` 相容 `go-kittyd v0.2.0` 前端）。
- 針對非 TTY WebSocket 環境實作強健的 Bounded In-Process `kittyd.Terminal`（背壓清理、顯式 TrueColor、首次 Resize 時序保護、雙向協調關閉、Panic 隔離）。

**Non-Goals:**
- 不實作 ACME / Let's Encrypt 自動簽發（正式公開憑證由外部 L7 Load Balancer 或 `--web-tls-cert`/`--web-tls-key` 提供）。
- 不修改上游 `go-kittyd v0.2.0` 原始碼或發佈新上游版本。
- 不實作 SSH 公鑰登入綁定帳號（帳號認證統一由 `internal/tui` + `internal/lobby` 處理）。

## Decisions

### 1. SSH 主機金鑰持久化：`internal/store` 預設 ＋ 檔案路徑覆寫

- **設計**：新增 `internal/store/migrations/002_server_keys.sql`：
  ```sql
  CREATE TABLE IF NOT EXISTS server_keys (
      key_name TEXT PRIMARY KEY,
      key_pem TEXT NOT NULL,
      created_at TEXT NOT NULL
  );
  ```
  於 `internal/store/server_keys.go` 實作 `GetOrCreateServerKey(ctx context.Context, keyName string, generateFn func() ([]byte, error)) ([]byte, error)`：
  1. 先查 `SELECT key_pem FROM server_keys WHERE key_name = ?`，若已存在則直接回傳（避免每次重啟多呼叫 `generateFn`）。
  2. 不存在時呼叫 `generateFn()`，再於單一原子交易／rqlite 批次執行 `INSERT OR IGNORE INTO server_keys (key_name, key_pem, created_at) VALUES (?, ?, ?)` 並隨即 `SELECT key_pem FROM server_keys WHERE key_name = ?` 回傳資料庫中最終勝出的那一份金鑰。
- **依賴隔離**：`internal/adapter/ssh` 不匯入 `internal/store`，改由 `cmd/qkmj` 在啟動階段呼叫 `resolveSSHHostKey(ctx, cfg, st)` 取得 PEM 位元組，再以 `ssh.WithHostKeyPEM(pemBytes)` 注入。若設定 `--ssh-host-key-path`，則優先從磁碟讀取（不存在時產生 Ed25519 OpenSSH PEM 並以 `0600` 原子寫入）。
- **替代方案**：僅用本機檔案路徑 → 在 `compose.yaml --profile ha` 多節點與 distroless 容器下必須額外維護共享 Secret/Volume 否則 fingerprint 會漂移，故選擇 Store 預設＋檔案覆寫。

### 2. SSH 閘道（`internal/adapter/ssh`）：`charm.land/wish/v2` + `wish/v2/bubbletea`

- **套件組合**：
  - 使用 `charm.land/wish/v2`、`charm.land/wish/v2/bubbletea`、`charm.land/wish/v2/activeterm` 與 `charm.land/ssh`。
  - 透過 `wish.WithHostKeyPEM(pemBytes)` 注入持久化金鑰；不啟用 OS 帳號／公鑰強制認證（直連進 TUI 登入）。
  - 中介層順序（由外到內）：`panicRecoveryMiddleware` → `sessionLimitMiddleware(maxSessions)` → `activeterm.Middleware()`（拒絕無 PTY 連線）→ `wishbubbletea.Middleware(handler)`。
  - 每個 SSH 會話在 `handler(sess ssh.Session)` 中讀取 `pty, _, active := sess.Pty()`，建立 `tui.NewModel(lobbyClient, tui.WithVersion(version), tui.WithInitialSize(pty.Window.Width, pty.Window.Height), tui.WithLogger(logger))` 並回傳 `tea.ProgramOption`（如 `tea.WithContext(sess.Context())`）。
  - 啟動時透過 `net.Listen("tcp", addr)` 先行綁定取得實際 `Addr()`（便於測試使用 `:0` 動態埠），再由 `srv.Serve(ln)` 服務；`Shutdown(ctx)` 呼叫 `srv.Shutdown(ctx)` 並等待會話 `WaitGroup` 歸零。

### 3. Web 閘道（`internal/adapter/web`）：永遠強制 TLS ＋ `GET /` Protocol Upgrade 分流

- **TLS 憑證管理**：
  - `loadOrGenerateTLSConfig(certPath, keyPath, extraHosts)`：
    - 若 `certPath != ""` 或 `keyPath != ""`：兩者皆須提供並以 `tls.LoadX509KeyPair` 載入，否則回傳 `ErrInvalidConfig`。
    - 若皆為空：以 `crypto/ecdsa`（`elliptic.P256()`）＋ `crypto/x509` 於記憶體產生有效 1 年的自簽憑證，內含 SANs：`DNSNames: ["localhost", ...extraHosts]`、`IPAddresses: [127.0.0.1, ::1]`（或解析 `extraHosts` 中之 IP），回傳 `tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}` 與 SHA-256 憑證指紋。
  - 注意 `http.Server` 的 `TLSNextProto`：WebSocket（RFC 6455）需跑在 HTTP/1.1 Upgrade 上（瀏覽器對 `wss://` 預設透過 ALPN 協商 `http/1.1`），Go 標準庫在 `TLSConfig.NextProtos` 未強制 `h2` 時會自然支援 HTTP/1.1 WebSocket Upgrade，同時可針對外部 L7 LB 反向代理保持最佳相容性（設定 `NextProtos: []string{"http/1.1"}` 可避免部分 L7 代理嘗試 RFC 8441 HTTP/2 Extended CONNECT 造成 gorilla/websocket 升級失敗！）。
- **路由與 `ginmill` 整合**：
  - 使用 `gin.New()`（`gin.ReleaseMode` + 結構化 Recovery/Logging，不印出雜亂 debug 輸出）搭配 `ginmill.Server` 掛載：
    - `GET /`：若 `websocket.IsWebSocketUpgrade(c.Request)` 為真 → 轉交 `k.WS(c)`；否則從 `go-kittyd` 內嵌 `frontend.GetFileSystem()` 讀取 `/index.html` 並以 `200 OK`、`text/html; charset=utf-8` 回傳。
    - `GET /ws` → `k.WS(c)`（相容 `go-kittyd v0.2.0` 內建前端 `main.ts`）。
    - `GET /dist/*filepath` → `k.Dist(c)`（`xterm.js` 與 `Sarasa Fixed TC` 字體資產）。
    - `GET /healthz` → JSON 狀態回應（與獨立 `:8081` 健康端點欄位一致）。
  - **Same-Origin CSWSH 防護**：實作 `buildOriginChecker(allowedOrigins []string) func(*http.Request) bool`：
    - 無 `Origin` 標頭（非瀏覽器原生 WS 測試工具或部分代理）：依嚴格策略僅允許同源或顯式允許（註：依 `gorilla/websocket` 預設，無 `Origin` 標頭時放行，有 `Origin` 標頭時比對 `originURL.Host` 與 `r.Host` 不分大小寫相符，或命中 `allowedOrigins` 白名單；跨來源 `Origin` 一律回傳 `false` → `403 Forbidden`）。

### 4. Bounded In-Process `kittyd.Terminal` 橋接器（`internal/adapter/web/bridge.go`）

`go-kittyd` 的 `HandleWebsocket` 透過兩個 goroutine 驅動 `Terminal`：`pumpTerminalToWS` 呼叫 `term.Read(buf)`、`pumpWSToTerminal` 呼叫 `term.Write(data)` 與 `term.Resize(rows, cols)`。為避免非 TTY、慢消費者與並發關閉陷阱，橋接器設計如下：

```text
WebSocket <-- pumpTerminalToWS <-- Read() <-- [Bounded OutCh (cap 128)] <-- tea.WithOutput(boundedWriter)
WebSocket --> pumpWSToTerminal --> Write() -> [io.Pipe (inW -> inR)]    --> tea.WithInput(inR)
WebSocket --> Resize(r,c)      -------------> [pendingSize + prog.Send(WindowSizeMsg)]
                                                     |
                                            bubbletea/v2 Program
                                        (WithColorProfile(TrueColor),
                                         WithWindowSize(80, 24),
                                         WithContext(sessionCtx),
                                         recover() panic guard)
```

- **顯式非 TTY 環境**：啟動 `tea.NewProgram(model, tea.WithInput(inR), tea.WithOutput(outW), tea.WithContext(sessCtx), tea.WithColorProfile(colorprofile.TrueColor), tea.WithWindowSize(80, 24), tea.WithoutSignalHandler())`。
- **有界輸出背壓保護**：`boundedWriter.Write(p)` 複製 `p` 並以有限逾時（例如 `WithBackpressureTimeout`，預設 `5s`）嘗試送入有界 `outCh`（預設容量 128 chunks）；若逾時仍無法消化，立即呼叫 `closeOnce()` 終止該停滯會話並回傳錯誤，絕不讓 `bubbletea/v2` 渲染迴圈永久卡死。
- **首次 Resize 時序保護**：`Resize(rows, cols)` 先驗證 `1 <= rows <= 500`、`1 <= cols <= 500`；透過 mutex 保存最新尺寸並安全呼叫 `prog.Send(tea.WindowSizeMsg{Width: cols, Height: rows})`（在非阻塞背景或啟動後同步補送最新尺寸，確保 `go-kittyd` `socket.onopen` 立刻送來的首次 `resize` 不會因 `prog.Run()` 剛啟動而被丟失或死鎖）。
- **協調式雙向關閉（`sync.Once`）**：無論是瀏覽器關閉（`kittyd` 呼叫 `term.Close()`）、玩家輸入 `/quit`（`prog.Run()` 返回）、或伺服器 `Gateway.Shutdown(ctx)`（取消父 `ctx`），皆統一觸發 `closeOnce`：取消 `sessCtx` → 關閉 `inW`/`inR` → 結束 `prog` → 關閉 `outCh`（讓 `Read` 返回 `io.EOF`），且 `Shutdown(ctx)` 等待所有活躍會話 `wg` 歸零。
- **單一會話 Panic 隔離**：在執行 `prog.Run()` 的 goroutine 內加上 `defer recover()`，攔截 panic、記錄結構化日誌並觸發 `closeOnce()`。

### 5. `cmd/qkmj` 啟動組裝與嚴格關機順序

- 維持 `--local-tui` 行為不變（不啟動 SSH/Web/Health 網路監聽，直接於本機終端互動）。
- 伺服器模式（未指定 `--local-tui`）：
  1. `setupRuntime` 開啟 `Store`、初始化 `BotFactory`、啟動 `Lobby`。
  2. 若 `cfg.sshAddr != ""`：呼叫 `resolveSSHHostKey(runCtx, cfg, rt.store)` 取得持久化 Ed25519 PEM → 建立並啟動 `ssh.Gateway`。
  3. 若 `cfg.webAddr != ""`：建立並啟動 `web.Gateway`（永遠強制 TLS）。
  4. 若 `cfg.healthAddr != ""`：啟動既有明文 HTTP 健康檢查端點。
  5. 任一監聽器錯誤或收到 `SIGINT`/`SIGTERM` 時，依序執行：
     - `sshGateway.Shutdown(shutdownCtx)`、`webGateway.Shutdown(shutdownCtx)`、`healthSrv.Shutdown(shutdownCtx)`（併行等待所有連線與 TUI 會話退場）
     - `rt.lobby.Close()`（安全中斷剩餘會話與 AI 牌桌）
     - `defer rt.store.Close()`（最後關閉資料庫）

## Risks / Trade-offs

- **Charm v2 `wish/v2` API 細節差異** → 於 Task 1.1 引入 `charm.land/wish/v2` 後立即以 `go doc` 驗證 `wish.WithHostKeyPEM`、`wishbubbletea.Middleware` 與 `colorprofile.TrueColor` 確切簽章，並以真實 SSH 客戶端握手測試驗證。
- **`go-kittyd` 使用 `gin` + `gorilla/websocket` 帶入新傳遞依賴** → 確保透過公開版本 `github.com/gjchentw/go-kittyd v0.2.0` 與 `github.com/ginmills/ginmill v1.2.0` 引入，不提交本地 `replace`，並驗證 `GOWORK=off make check` 與 `govulncheck ./...` 全數通過。
- **外部 L7 LB 代理自簽 HTTPS 後端** → 在 `TLSConfig.NextProtos` 限定 `http/1.1` 避免 HTTP/2 WebSocket 升級不相容，且在 `compose.yaml` 與文件中清楚標註 L7 LB 反向代理設定要點（保留 `Host` / `Upgrade` / `Connection` 標頭，並於後端啟用自簽憑證信任或 skip-verify）。
- **覆蓋率門檻 `>= 90.0%`** → `internal/store`、`internal/adapter/ssh`、`internal/adapter/web` 與 `cmd/qkmj` 皆以真實 loopback TCP/SSH/TLS/WebSocket 測試覆蓋正常、錯誤、背壓、CSWSH、Panic 與關機路徑，維持整體覆蓋率 `>= 90.0%`。
