# Spec Delta

## MODIFIED Requirements

### Requirement: QKMJ 95p3+ 初始金額、登入救濟與全服排名
新註冊帳號初始賭幣 SHALL 為 `20000`、初始 `vip_level` 為 `0`。真人登入成功時，系統 SHALL 在單一原子批次內將 `login_count` 加 1、更新 `last_login_at` 與 `last_node_name`；若 `balance < 基本金額(vip_level) - 5000`（不限已玩局數），自動將 `balance` 補回該等級基本金額、扣除 `補血量 ÷ 10` 經驗值（下限 `0`）、依新經驗值即時檢核降級並更新 `vip_level`，回傳 `ReliefGranted=true`、`ExpPenalty`、`OldVIPLevel` 與 `NewVIPLevel`。全服排名仍僅於 `games_played >= 16` 之帳號間依金額計算（同分並列），未滿 16 局無排名。

#### Scenario: 滿 16 局且金額低於 20000 登入觸發救濟
- **WHEN** 一般等級帳號餘額為 `-3500`、經驗值 `3000`、已玩 `16` 局的玩家於節點 `calm-otter` 登入成功
- **THEN** 系統原子將餘額補回 `20000`（補血量 `23500`）、經驗值扣除 `2350` 變為 `650`、記錄 `last_node_name="calm-otter"`、`login_count` 加 1，並回傳 `ReliefGranted=true`、`ExpPenalty=2350`

#### Scenario: 未滿 16 局不觸發救濟亦不計排名
- **WHEN** 一般等級帳號餘額為 `15000`、已玩 `15` 局的玩家登入並查詢戰績；另有未滿 16 局但餘額為 `10000`、經驗值 `50` 之玩家登入
- **THEN** 餘額 `15000` 者未低於門檻故不補血且無排名；餘額 `10000` 者雖未滿 16 局仍觸發分級補血回 `20000`、經驗值扣抵歸 `0`，但排名結果仍標記為無排名

#### Scenario: 高階 VIP 登入補血扣經驗值不足門檻時即時降級
- **WHEN** 鐵卡帳號（`vip_level=2`，基本金額 `50000`，門檻 `45000`）餘額為 `40000`、經驗值 `10200` 登入成功
- **THEN** 系統原子將餘額補回 `50000`、經驗值扣除 `1000` 為 `9200`、`vip_level` 降級更新為 `1`（錫卡），並回傳 `ReliefGranted=true`、`ExpPenalty=1000`、`OldVIPLevel=2`、`NewVIPLevel=1`

#### Scenario: 同分並列全服排名計算
- **WHEN** 合格（>= 16 局）帳號餘額分別為 `50000`、`30000`、`30000`、`10000`
- **THEN** 兩名 `30000` 帳號之排名皆為 `2/4`，`10000` 帳號之排名為 `4/4`

### Requirement: 帳號經驗值持久化與原子結算經驗值增量
系統 SHALL 透過向下相容遷移在 `accounts` 表新增 `exp INTEGER NOT NULL DEFAULT 0` 與 `vip_level INTEGER NOT NULL DEFAULT 0`（遷移時對既有帳號依現有 `exp` 與 `balance` 回填初始等級，SQLite 與 rqlite 皆相容）。`SettleHand` SHALL 於既有原子批次內同步更新四家 `balance`、`exp` 與依雙條件評估後之 `vip_level`，驗證每席 `ExpDelta >= 0` 且和局 MUST 要求 `ExpDelta == 0`，並回傳四席之 `OldExp`、`NewExp`、`OldLevel` 與 `NewLevel` 供上層判定升等。重複 `HandID` 遭冪等拒絕時 MUST 不異動經驗值與等級。

#### Scenario: 胡牌結算原子累加四家（含 AI）經驗值並回傳結算前後經驗值
- **WHEN** 節點以唯一 `hand_id` 結算一局胡牌（含真人與 `QKMJ0`，`ExpDelta` 皆為 `10`），其中一名一般等級玩家結算後 `exp` 達 `5000` 且餘額達 `30000`
- **THEN** 四家 `exp` 依相對增量原子累加、達雙條件者 `vip_level` 同步升為 `1`、`SettleHand` 回傳四席精確之 `OldExp`/`NewExp`/`OldLevel`/`NewLevel`，且重複送入相同 `hand_id` 遭拒而不二次累加

#### Scenario: 和局含非零經驗值或任一席為負數經驗值遭拒絕
- **WHEN** 呼叫 `SettleHand` 結算和局時帶入 `ExpDelta=5`，或胡牌結算任一席帶入 `ExpDelta=-5`
- **THEN** 系統回傳 `ErrInvalidSettlement`，四家餘額、`exp` 與 `vip_level` 皆不變動

### Requirement: 內建 AI 帳號專屬原子破產救濟
系統 SHALL 提供語意原子操作 `GrantBotRelief(ctx, username)` 專供內建 AI 帳號（`QKMJ0`–`QKMJ9`）執行與真人一致之 QKMJ 0.95p4 分級破產救濟：驗證帳號存在且具備 `bot` 角色（非 AI 帳號 MUST 回傳 `ErrInvalidRole`）；當 `balance < 基本金額(vip_level) - 5000`（不限局數）時，於單一原子批次將 `balance` 補回該等級基本金額、扣除 `補血量 ÷ 10` 經驗值（下限 `0`）並即時檢核降級更新 `vip_level`，回傳 `ReliefGranted=true`、`ExpPenalty`、`OldVIPLevel` 與 `NewVIPLevel`；未低於門檻時 MUST 不寫入並回傳 `ReliefGranted=false`。

#### Scenario: 滿 16 局且餘額低於 20000 之 AI 帳號原子獲得救濟
- **WHEN** 一般等級之 `QKMJ0` 餘額為 `-4500`、經驗值 `3000`，系統呼叫 `GrantBotRelief(ctx, "qkmj0")`
- **THEN** 系統於單一原子批次將 `QKMJ0` 餘額更新為 `20000`、經驗值扣除 `2450` 為 `550`，並回傳 `ReliefGranted=true`、`OldBalance=-4500`、`Account.Balance=20000`、`ExpPenalty=2450`

#### Scenario: 未滿 16 局或餘額不低於 20000 之 AI 不觸發救濟
- **WHEN** 一般等級 `QKMJ1` 餘額為 `15000`（等於門檻 `15000`），以及 `QKMJ2` 餘額為 `25000`，分別呼叫 `GrantBotRelief`；另有未滿 16 局但餘額 `-1000` 之 `QKMJ3` 呼叫 `GrantBotRelief`
- **THEN** `QKMJ1` 與 `QKMJ2` 回傳 `ReliefGranted=false` 且餘額不變；`QKMJ3` 取消局數限制後成功獲得補血至 `20000` 並依公式扣抵經驗值

#### Scenario: 對非 AI 真人帳號呼叫 GrantBotRelief 遭拒絕
- **WHEN** 呼叫端對真人帳號 `Alice99` 呼叫 `GrantBotRelief(ctx, "Alice99")`
- **THEN** 系統回傳包裝 `ErrInvalidRole` 之錯誤且不修改資料庫餘額

### Requirement: 管理員帳號清單查詢與原子維運操作
`store.Store` SHALL 提供參數化查詢之 `ListAccounts(ctx, AccountFilter)`，以及採原子批次 `ExecBatch` 之管理員操作：`AdminResetPassword`、`AdminSetBalance`、`AdminSetExp`（拒絕負值）、`AdminAssignRole`、`AdminRevokeRole`、`AdminBanAccount`、`AdminUnbanAccount` 與 `AdminDeleteAccount`。其中 `AdminSetBalance` 與 `AdminSetExp` MUST 於同一原子批次內依雙條件重算並更新 `vip_level`；除刪除與查詢外皆 MUST 寫入 `moderation_logs`，且所有修改／刪除操作 MUST 拒絕內建機器人帳號。

#### Scenario: 管理員重設密碼、調整籌碼與經驗值並記錄稽核日誌
- **WHEN** 呼叫端對真人帳號 `Alice` 依序執行 `AdminResetPassword`、`AdminSetBalance(50000)` 與 `AdminSetExp(12000)`
- **THEN** `Alice` 可使用新密碼登入，`GetAccount` 回報 `Balance=50000`、`Exp=12000` 且 `VIPLevel=2`（鐵卡），且 `ListModerationLogs` 保留三筆對應稽核紀錄；對 `QKMJ0` 執行或傳入負經驗值皆回傳明確錯誤

#### Scenario: 依金額、局數與封鎖狀態篩選帳號並原子刪除指定帳號
- **WHEN** 資料庫存有多名不同籌碼／局數／封鎖狀態之真人帳號與內建機器人，呼叫端以 `AccountFilter` 查詢後對一般帳號執行 `AdminDeleteAccount`，並嘗試刪除 `QKMJ0`
- **THEN** `ListAccounts` 預設排除機器人並精確回傳符合條件之帳號與角色；`AdminDeleteAccount` 成功移除真人帳號及其關聯資料；嘗試刪除 `QKMJ0` 遭拒並保留該機器人帳號
