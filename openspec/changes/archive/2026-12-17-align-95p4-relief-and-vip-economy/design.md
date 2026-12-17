# Design

## Context

詳見 `proposal.md`。目前 `go-qkmj` 的 VIP 與經濟實作有兩個結構前提：
1. [`cmd/qkmj/arch_test.go`](file:///home/antigravity/gjchentw/go-qkmj/cmd/qkmj/arch_test.go#L23-L32) 強制執行單向分層：`internal/rules` 與 `internal/store` 皆不得匯入其他 `internal/*` 套件；跨層由 `cmd/qkmj` 接線。
2. 先前 `2026-12-07-add-vip-exp-levels` 採「純由 `exp` 即時推導等級、不存 `vip_level`」，並保留 0.95p3 的「滿 16 局且 `< 20,000` 免費補回 `20,000`」。

本次對齊 QKMJ 0.95p4 原版規則後，升級須「經驗值與餘額皆達標」、降級僅在「經驗值不足時」發生（滯後行為），因此單憑 `(exp, balance)` 已無法唯一還原「是否曾達標升級而後輸錢」，必須在資料庫持久化 `vip_level`。

## Goals / Non-Goals

**Goals:**
- 以純函式在 `internal/rules/vip.go` 完整定義 0.95p4 六階基本金額、補血門檻（`基本金額 − 5,000`）、分級補血與扣經驗值公式（`補血量 ÷ 10`，`exp >= 0`）、滯後升降級規則與固定 `+10` 局經驗值。
- 透過單一向下相容遷移 `004_vip_level.sql` 在 SQLite 與 rqlite 持久化 `accounts.vip_level`，並於 `SettleHand`、`Authenticate`、`GrantBotRelief`、`AdminSetBalance`、`AdminSetExp` 單一原子批次內保持 `balance`、`exp`、`vip_level` 三者一致。
- 維持現行補血觸發時機（真人於登入、AI 於入桌與四圈結束後），全數改採統一 0.95p4 分級補血與扣經驗值規則。
- 維持 `internal/store` 零 `internal/*` 匯入之分層不變量，並透過跨套件一致性測試防止規則常數漂移。

**Non-Goals:**
- 不實作 1996 年重設風波的一次性「經驗值換回舊金額（1:20）」機制。
- 不實作真人打牌中途或每局結算後即時補血，亦不踢除負債玩家。
- 不變更全服排名門檻（`RankMinGames = 16` 維持不變）。
- 不新增額外 VIP 管理指令（既有 `qkmj mjrec setmoney` / `setexp` 已涵蓋手動調整）。

## Decisions

### 1. `internal/rules/vip.go` 擴充純領域函式並將開／進桌資格改吃 `VIPLevel`

- **選擇**：
  - `VIPTier` 新增 `BaseBalance int64`（一般 `20000`、錫卡 `30000`、鐵卡 `50000`、銅卡 `100000`、銀卡 `250000`、金卡 `500000`），提供 `(l VIPLevel) BaseBalance() int64` 與 `(l VIPLevel) ReliefThreshold() int64`（回傳 `BaseBalance - 5000`）。
  - 新增 `EvaluateVIPLevel(current VIPLevel, exp, balance int64) VIPLevel`：
    1. 若 `current` 非法（`> VIPLevelGold`）則鉗制為 `VIPLevelGeneral`。
    2. **降級檢核**：若 `exp < current.MinExp()`，立即降為 `VIPLevelForExp(exp)`（再依新等級繼續檢核是否符合更高階，實際上不可能更高）。
    3. **升級檢核**：由 `VIPLevelGold` 往下掃描至 `current + 1`，找到第一個同時滿足 `exp >= lv.MinExp() && balance >= lv.BaseBalance()` 的等級即升至該階（支援一次連跳多級，例如管理員直接調整籌碼與經驗值）。
    4. 其餘情況維持 `current`（輸錢但經驗值仍夠時絕不降級，才能在跌破 `BaseBalance - 5000` 時觸發高階補血）。
  - 新增 `ComputeRelief(level VIPLevel, balance, exp int64) ReliefCalc`：
    - 若 `balance >= level.ReliefThreshold()`，回傳 `Granted: false`（其餘維持原值）。
    - 否則 `reliefAmount = level.BaseBalance() - balance`、`expPenalty = reliefAmount / 10`（整數除法）、`newExp = max(0, exp - expPenalty)`、`newLevel = EvaluateVIPLevel(level, newExp, level.BaseBalance())`。
  - `ExpDeltaForHand(balanceDelta int64, incrementGames bool) int64`：保留函式簽章以減少不必要破壞，但 `incrementGames == true` 時一律回傳 `ExpPerHand`（`10`），`false` 回傳 `0`。
  - `ServeStakesCap(lv VIPLevel, isAdmin bool)`、`ValidateServeStakes(lv VIPLevel, isAdmin bool, base, perFan int)`、`JoinStakesCap(lv VIPLevel, isAdmin bool)`、`CanJoinStakes(lv VIPLevel, isAdmin bool, base, perFan int)` 改接 `VIPLevel`。
- **理由**：讓編譯器在編譯期強制檢查所有呼叫端改用持久化 `VIPLevel`，徹底杜絕漏改造成仍以 `Exp` 單獨推導的潛在 bug。
- **替代方案**：保留舊的 `exp int64` 簽章並另增 `*ForLevel` 函式——遭拒，會留下兩套容易誤用的 API。

### 2. 資料庫遷移 `004_vip_level.sql` 與既有資料回填

- **選擇**：新增 `internal/store/migrations/004_vip_level.sql`：
  ```sql
  ALTER TABLE accounts ADD COLUMN vip_level INTEGER NOT NULL DEFAULT 0;

  UPDATE accounts
  SET vip_level = CASE
      WHEN exp >= 100000 AND balance >= 500000 THEN 5
      WHEN exp >= 50000  AND balance >= 250000 THEN 4
      WHEN exp >= 20000  AND balance >= 100000 THEN 3
      WHEN exp >= 10000  AND balance >= 50000  THEN 2
      WHEN exp >= 5000   AND balance >= 30000  THEN 1
      ELSE 0
  END;
  ```
- **理由**：單純標準 SQL，對 SQLite（`modernc.org/sqlite`）與 rqlite 皆完全相容且冪等執行一次；既有帳號依 0.95p4 雙條件自動初始化合理等級。

### 3. `internal/store` 零 `internal/*` 匯入與跨套件常數一致性保證

- **選擇**：在 `internal/store/vip.go` 以未匯出純函式實作對應 0.95p4 六階表、`evaluateVIPLevel` 與 `computeRelief`（`Account.VIPLevel` 型別為 `int`，範圍 `0..5`），並在 `cmd/qkmj/adapter_test.go` 新增跨套件一致性測試，逐一比對 `internal/rules` 與 `internal/store`（透過 `SettleHand` / `Authenticate` / `GrantBotRelief` 邊界行為）在六階全部邊界上完全一致。
- **理由**：零改動 `arch_test.go`、不破壞 `store.Open` 既有呼叫端與測試建構式，同時確保單一規則語意零漂移。
- **替代方案**：在 `arch_test.go` 開放 `store` 匯入 `rules`——遭拒，會破壞 `store` 獨立於遊戲領域規則的分層隔離原則。

### 4. 原子批次更新策略（`Authenticate`、`GrantBotRelief`、`SettleHand`、`AdminSet*`）

- **`Authenticate` 與 `GrantBotRelief`**：
  - 載入帳號後以 `computeRelief(row.account.VIPLevel, row.account.Balance, row.account.Exp)` 計算目標值；若 `Granted == true`，於單一 `ExecBatch` 中以條件式 `UPDATE accounts SET balance = CASE WHEN balance < ? THEN ? ELSE balance END, exp = CASE WHEN balance < ? THEN ? ELSE exp END, vip_level = CASE WHEN balance < ? THEN ? ELSE vip_level END ... WHERE id = ?` 落盤（`Authenticate` 一併更新 `login_count`、`last_login_at`、`last_node_name`），並於重讀確認實際生效後回傳 `ReliefGranted`、`ExpPenalty`、`OldVIPLevel`、`NewVIPLevel`。
  - 保留條件式 `CASE WHEN balance < threshold`，延續原有防跨節點並發覆寫保護。
- **`SettleHand`**：
  - 載入四席帳號列取得 `oldBalance`、`oldExp`、`oldLevel`，計算每席 `newBalance = oldBalance + e.Delta`、`newExp = oldExp + e.ExpDelta`、`newLevel = evaluateVIPLevel(oldLevel, newExp, newBalance)`，在既有單一 `ExecBatch` 中同步寫入 `vip_level = ?`，並回傳 `SettlementAccountOutcome{Username, OldExp, NewExp, OldLevel, NewLevel}`。
- **`AdminSetBalance` 與 `AdminSetExp`**：
  - 於既有 `ExecBatch` 中同步以 `evaluateVIPLevel(oldLevel, newExp, newBalance)` 更新 `vip_level`，使 `mjrec setmoney` 與 `mjrec setexp` 操作後等級立即同步。

### 5. `table`、`lobby`、`tui`、`mjrec` 事件與顯示連動

- `table.SettlementSeatOutcome` 擴充 `OldLevel`、`NewLevel`（型別 `rules.VIPLevel`）；`Table.broadcastLevelUps` 改比對 `seatOut.NewLevel > seatOut.OldLevel`。
- `table.BotReliefOutcome` 與 `table.BotReliefEvent` 擴充 `ExpPenalty int64`、`OldLevel rules.VIPLevel`、`NewLevel rules.VIPLevel`。
- `lobby.AccountInfo` 新增 `VIPLevel rules.VIPLevel`；`lobby.AuthOutcome` 新增 `ExpPenalty int64`、`OldVIPLevel rules.VIPLevel`、`NewVIPLevel rules.VIPLevel`。
- `tui.FormatLoginGreeting` 改接受 `lobby.AuthOutcome`（或帶入補血明細參數），顯示「系統已為您補足救濟金至 `<Balance>` 元（扣除經驗值 `<ExpPenalty>`）！」；若 `NewVIPLevel < OldVIPLevel` 追加一行「因經驗值不足，您的等級已由 `<Old>` 降為 `<New>`。」。
- `tui.FormatBotReliefNotice` 顯示實際 `NewBalance`，若有 `ExpPenalty > 0` 附帶「（扣經驗值 `<ExpPenalty>`）」，若有降級附帶「，等級降為 `<New>`」。
- `cmd/qkmj/mjrec.go` 顯示帳號等級改用 `rules.VIPLevel(acc.VIPLevel).Name()`。

## Risks / Trade-offs

- **[Risk] 既有測試大量依賴 0.95p3 補血（滿 16 局、< 20,000、不扣經驗）或 5/10/15 經驗值** → Mitigation：透過 TDD 依序更新各層單元與整合測試，並執行完整 `make check` 與 `GOWORK=off make check` 驗證覆蓋率達 90% 以上。
- **[Risk] `store` 與 `rules` 分別維護六階常數可能日後漂移** → Mitigation：於 `cmd/qkmj/adapter_test.go` 建立跨套件一致性測試，每次 CI 皆自動驗證六階門檻、基本金額、升降級與補血計算完全一致。
- **[Risk] 單純 `balance` 下跌時不降級，若玩家登入補血後扣經驗值才降級，TUI 與 `/stat` 必須一致讀取 `VIPLevel`** → Mitigation：將 `ServeStakesCap` 等函式簽章改為吃 `rules.VIPLevel`，並清查所有 `VIPLevelForExp` 呼叫端確保僅用於純規則推導而非呈現帳號現行等級。

## Migration Plan

1. 節點升級並啟動時，既有遷移引擎自動偵測並執行 `004_vip_level.sql`，於 SQLite 或 rqlite 原子新增 `vip_level` 欄位並回填既有帳號等級。
2. 回滾考量：新增欄位對舊版無相依性（舊版未查詢該欄）；若需降版可保留欄位不影響既有讀寫。
