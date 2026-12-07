# Spec Delta

## ADDED Requirements

### Requirement: VIP 自訂底／台開桌與進桌門檻
系統 SHALL 擴充 `/serv` 與 `/join` 指令以支援 0.95p4+ 底／台設定與 VIP 等級門檻：
- `/serv [底/台] [密碼]`（`/s`、`/open`）同時相容 `/serv`、`/serv <密碼>`（單一參數不含 `/` 為密碼、`500/200`）、`/serv <底/台> [密碼]` 與 `/serv <底> <台> [密碼]`；開桌前刷新最新帳號並依 `rules.ValidateServeStakes` 驗證（`RoleAdmin` 上限 `3000/1500`），越界或格式無效 MUST 明確拒絕並提示個人上限，成功時通知「開桌: 底/台 <底>/<台>」。
- `/join <桌長> [密碼]` 進桌前刷新帳號並依 `rules.CanJoinStakes` 檢查門檻，不足時拒絕並提示等級不夠；`/ai` 召喚內建機器人不受底／台限制。

#### Scenario: /serv 向下相容單一密碼並支援自訂底台與越界拒絕
- **WHEN** 鐵卡玩家 `Alice`（經驗值 `10000`，上限 `1000/500`）先後執行 `/serv pass123`、`/serv 1000/500 pass123`、`/serv 1000 500 pass123` 與 `/serv 2000 1000`
- **THEN** `/serv pass123` 開出 `500/200` 設密桌；`/serv 1000/500 pass123` 與 `/serv 1000 500 pass123` 皆開出 `1000/500` 設密桌並回報「開桌: 底/台 1000/500」；`/serv 2000 1000` 遭明確拒絕並回報鐵卡上限

#### Scenario: /join 依最新經驗值檢查進桌門檻且 RoleAdmin 與 /ai 不受限
- **WHEN** 鐵卡桌長開設 `1000/500` 牌桌，等級 0 玩家、等級 1 錫卡玩家與 `RoleAdmin` 玩家分別執行 `/join`，且桌長呼叫 `/ai` 召喚經驗值為 `0` 之 `QKMJ0`
- **THEN** 等級 0 玩家遭拒並留在閒置；等級 1 錫卡玩家（可進高一級鐵卡桌）、`RoleAdmin` 與 `/ai` 召喚之 `QKMJ0` 皆成功入座

### Requirement: 牌桌底／台與戰績經驗查詢欄位
`/table` 與 `/free` 回傳之 `TableListing` SHALL 附帶每桌之 `Base` 與 `PerFan`；`/stat` 回傳之 `StatEvent` SHALL 附帶帳號累計經驗值 `Exp` 以及目前在線／所在桌狀態（`Online` 與 `HostUsername`）；`/help` 清單 SHALL 同步更新 `/serv [底/台] [密碼]` 說明。

#### Scenario: /free 顯示牌桌底台且 /stat 回報經驗值與在線狀態
- **WHEN** 玩家於 `1000/500` 牌桌內時，另一玩家執行 `/free` 與 `/stat <該玩家>`
- **THEN** `/free` 之 `TableListing` 包含 `Base=1000`、`PerFan=500`；`/stat` 之 `StatEvent` 包含帳號 `Exp`、在線狀態與所在桌長名稱
