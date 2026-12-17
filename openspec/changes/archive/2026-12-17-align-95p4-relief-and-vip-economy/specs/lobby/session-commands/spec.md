# Spec Delta

## MODIFIED Requirements

### Requirement: VIP 自訂底／台開桌與進桌門檻
系統 SHALL 擴充 `/serv` 與 `/join` 支援 0.95p4 底／台與持久化 VIP 等級門檻：
- `/serv [底/台] [密碼]` 相容單一密碼與自訂底台，開桌前刷新帳號並依 `Account.VIPLevel` 呼叫 `rules.ValidateServeStakes`（`RoleAdmin` 上限 `3000/1500`），越界拒絕並提示上限。
- `/join <桌長> [密碼]` 進桌前依 `Account.VIPLevel` 呼叫 `rules.CanJoinStakes` 檢查門檻；`/ai` 不受限。
- 登入回傳 `AuthOutcome` SHALL 攜帶分級補血結果（`ReliefGranted`、`ExpPenalty`、`OldVIPLevel`、`NewVIPLevel`）。

#### Scenario: /serv 向下相容單一密碼並支援自訂底台與越界拒絕
- **WHEN** 鐵卡玩家 `Alice`（`VIPLevel=鐵卡`，上限 `1000/500`）先後執行 `/serv pass123`、`/serv 1000/500 pass123`、`/serv 1000 500 pass123` 與 `/serv 2000 1000`
- **THEN** `/serv pass123` 開出 `500/200` 設密桌；`/serv 1000/500 pass123` 與 `/serv 1000 500 pass123` 皆開出 `1000/500` 設密桌並回報「開桌: 底/台 1000/500」；`/serv 2000 1000` 遭明確拒絕並回報鐵卡上限

#### Scenario: /join 依最新經驗值檢查進桌門檻且 RoleAdmin 與 /ai 不受限
- **WHEN** 鐵卡桌長開設 `1000/500` 牌桌，持久化等級為 0（即使經驗值已達 5000 但餘額未達標未升級）、等級 1 錫卡與 `RoleAdmin` 玩家分別執行 `/join`，且桌長呼叫 `/ai` 召喚 `QKMJ0`
- **THEN** 持久化等級為 0 之玩家遭拒並留在閒置；等級 1 錫卡玩家、`RoleAdmin` 與 `/ai` 召喚之 `QKMJ0` 皆成功入座
