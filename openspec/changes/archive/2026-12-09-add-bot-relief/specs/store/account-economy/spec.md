# store/account-economy Spec Delta

## ADDED Requirements

### Requirement: 內建 AI 帳號專屬原子破產救濟
系統 SHALL 提供語意原子操作 `GrantBotRelief(ctx, username)` 專供內建 AI 帳號（具備 `bot` 角色之 `QKMJ0`–`QKMJ9`）執行與真人一致之破產救濟：驗證帳號存在且具備 `bot` 角色（非 AI 帳號 MUST 拒絕並回傳包裝 `ErrInvalidRole` 之錯誤）；當 `balance < 20000` 且 `games_played >= 16` 時，以條件式原子 SQL `CASE` 將 `balance` 補回 `20000` 並回傳 `ReliefGranted=true`；未符合條件時 MUST 不執行寫入並回傳 `ReliefGranted=false`。

#### Scenario: 滿 16 局且餘額低於 20000 之 AI 帳號原子獲得救濟
- **WHEN** `QKMJ0` 累積 `games_played=16` 且餘額為 `-4500`，系統呼叫 `GrantBotRelief(ctx, "qkmj0")`
- **THEN** 系統於單一原子批次將 `QKMJ0` 餘額更新為 `20000` 並回傳 `ReliefGranted=true`、`OldBalance=-4500`、`Account.Balance=20000`

#### Scenario: 未滿 16 局或餘額不低於 20000 之 AI 不觸發救濟
- **WHEN** `QKMJ1` 累積 `games_played=15` 且餘額為 `-1000`，以及 `QKMJ2` 累積 `games_played=20` 且餘額為 `25000`，分別呼叫 `GrantBotRelief`
- **THEN** 兩者皆回傳 `ReliefGranted=false` 且餘額維持不變

#### Scenario: 對非 AI 真人帳號呼叫 GrantBotRelief 遭拒絕
- **WHEN** 呼叫端對真人帳號 `Alice99` 呼叫 `GrantBotRelief(ctx, "Alice99")`
- **THEN** 系統回傳包裝 `ErrInvalidRole` 之錯誤且不修改資料庫餘額
