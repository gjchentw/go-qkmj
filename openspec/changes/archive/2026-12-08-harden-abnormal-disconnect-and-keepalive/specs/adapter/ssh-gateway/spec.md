# adapter/ssh-gateway Spec Delta

## MODIFIED Requirements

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
