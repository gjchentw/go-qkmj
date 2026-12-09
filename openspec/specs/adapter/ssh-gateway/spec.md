# adapter/ssh-gateway Specification

## Purpose

定義 `internal/adapter/ssh` 基於 `charm.land/wish/v2` 之薄型 SSH 終端機閘道契約：負責持久化 Ed25519 主機金鑰指紋注入、免 OS 帳號直連 TUI 登入、PTY 與視窗尺寸事件橋接、同時連線上限控制、單一會話 Panic 隔離與優雅關機。

## Requirements

### Requirement: 薄型 wish/v2 SSH 終端閘道與零子行程約束
`internal/adapter/ssh` SHALL 透過 Functional Options（`NewGateway(lobbyClient, opts...)`）建立基於 `charm.land/wish/v2` 之 SSH 伺服器，於同進程內為每條具備 PTY 的連線啟動獨立的 `bubbletea/v2`（`tui.Model`）會話，MUST NOT 呼叫 `os/exec` 或直接匯入 `internal/store`。連線階段無須預先註冊 SSH 公鑰或 OS 密碼，連入後直接進入 `internal/tui` 帳號密碼登入流程；未請求 PTY 的非互動 SSH 連線（如純指令執行）MUST 予以拒絕並提示需啟用終端 PTY。

#### Scenario: SSH 客戶端連線後進入 TUI 並支援視窗尺寸調整
- **WHEN** SSH 客戶端以 PTY 連線至 `ssh.Gateway` 並送出視窗尺寸變更（window-change）事件
- **THEN** 閘道層在同一進程啟動 `tui.Model`，畫面正確輸出 80×24 登入歡迎訊息與節點名稱，且視窗調整事件同步轉發至 `bubbletea/v2`

#### Scenario: 非 PTY SSH 連線被安全拒絕
- **WHEN** SSH 客戶端未申請 PTY 直接送出遠端指令
- **THEN** 閘道層拒絕啟動遊戲會話並回傳明確提示訊息後關閉通道

### Requirement: 持久化 Ed25519 主機金鑰與啟動指紋輸出
`ssh.Gateway` SHALL 支援透過 `WithHostKeyPEM(pemBytes)` 注入持久化之 Ed25519 主機私鑰（由 Composition Root 自 `internal/store` 或指定金鑰檔案載入），並提供純函式 `GenerateEd25519PEM()` 與 `HostKeyFingerprint(pemBytes)` 計算 OpenSSH 標準 `SHA256:...` 指紋；於啟動日誌記錄該指紋，並於無效 PEM 輸入時於建構期回傳 `ErrInvalidConfig`。

#### Scenario: 相同持久化 PEM 重啟後呈現一致 SSH 指紋
- **WHEN** 以同一份持久化 Ed25519 PEM 連續兩次啟動 `ssh.Gateway` 並以真實 SSH 客戶端握手驗證
- **THEN** 兩次握手取得之伺服器主機公鑰與 `SHA256:...` 指紋完全一致

### Requirement: 會話上限、斷線清理、Panic 隔離與優雅關機
`ssh.Gateway` SHALL 強制執行最大同時連線數（`WithMaxSessions`，超過上限時回傳友善提示並拒絕新會話），每個會話外層 MUST 具備 `recover()` Panic 隔離以記錄結構化日誌並保護其他在線連線。當 SSH 客戶端異常關閉、心跳探測逾時、會話 Panic 或 `Gateway.Shutdown(ctx)` 執行時，閘道層 MUST 確保 `tui.Model.Close(cleanCtx, lobby.DisconnectClientClosed)` 被執行以立即釋放 `Lobby` 會話與所在牌桌座位，並統一透過注入之 `slog.Logger` 分級記錄（正常取消不誤報錯誤）。`ssh.Gateway` 亦 SHALL 透過 `WithKeepAliveInterval`（預設 `30s`，`0` 停用）與 `WithKeepAliveTimeout`（預設 `15s`）定期發送 `keepalive@openssh.com` 探測，於對端無回應時主動中斷僵死連線。

#### Scenario: 超過同時連線上限與優雅關機零洩漏
- **WHEN** `ssh.Gateway` 設定 `MaxSessions=1` 且已有 1 條連線在線時有第 2 條連線進入，隨後呼叫 `Shutdown(ctx)`
- **THEN** 第 2 條連線立即收到連線數已滿提示並被關閉；`Shutdown(ctx)` 順利結束第 1 條會話、觸發斷線清理且不遺留 goroutine

#### Scenario: SSH 客戶端直接中斷連線時自動觸發 Lobby.Disconnect 與牌桌清理
- **WHEN** 玩家透過 SSH 登入並入座牌桌後，不輸入 `/quit` 而直接關閉 SSH 連線
- **THEN** `ssh.Gateway` 於會話結束時自動呼叫 `Lobby.Disconnect(..., DisconnectClientClosed)`，該帳號立即自大廳離線且牌桌座位釋放（或房主斷線解散牌桌），不殘留殭屍連線或 goroutine

#### Scenario: SSH Keepalive 探測逾時主動中斷無回應對端
- **WHEN** `ssh.Gateway` 以短週期設定 `WithKeepAliveInterval` 與 `WithKeepAliveTimeout`，且已連線之 SSH 客戶端停止回應 `keepalive@openssh.com` 請求
- **THEN** 閘道層於逾時後主動關閉該 SSH 連線，進而觸發會話結束與 `Lobby.Disconnect(..., DisconnectClientClosed)` 清理
