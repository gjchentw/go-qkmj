# Proposal

## Why

比對 QKMJ 0.95p4 原版考古紀錄與目前 `go-qkmj` 實作後，發現經濟與 VIP 等級系統仍有四項關鍵落差：補血仍停留在 0.95p3 的「滿 16 局且低於 20,000 免費補回 20,000」、每局經驗值增量為 `5/10/15` 而非原版固定 `+10`、VIP 等級僅依經驗值推導而缺少「餘額達標才升級、經驗值不足才降級」的滯後機制，且補血未依原版扣除「補血量 ÷ 10」經驗值。補齊此缺口可完整還原 QKMJ 0.95p4 的核心經濟循環與 VIP 卡階級體驗。

## What Changes

- **VIP 六階等級表與滯後升降級（`internal/rules`）**：
  - 為六階 VIP（一般／錫卡／鐵卡／銅卡／銀卡／金卡）補上原版基本金額（`20,000`／`30,000`／`50,000`／`100,000`／`250,000`／`500,000`）與補血門檻（`基本金額 − 5,000`）。
  - 新增純函式 `EvaluateVIPLevel(current, exp, balance)`：升級須「經驗值與餘額同時達標」；降級僅在「經驗值低於當前等級門檻」時發生（單純輸牌未補血不降級）。
  - 新增純函式 `ComputeRelief(level, balance, exp)`：當 `balance < 基本金額 − 5,000` 時補回該等級基本金額，並扣除 `補血量 ÷ 10` 經驗值（`exp` 下限為 `0`），扣完後立即依新經驗值檢核降級。
  - **BREAKING**：`ExpDeltaForHand` 改為原版固定公式——胡牌結算（`incrementGames == true`）四家一律 `+10`，和局為 `0`；底／台開桌與進桌資格判定函式（`ServeStakesCap`、`ValidateServeStakes`、`JoinStakesCap`、`CanJoinStakes`）改以持久化之 `VIPLevel` 為輸入。
- **資料庫 `vip_level` 持久化與原子補血／結算（`internal/store`）**：
  - 新增向下相容遷移 `004_vip_level.sql`，於 `accounts` 表新增 `vip_level INTEGER NOT NULL DEFAULT 0` 並依既有帳號之 `exp` 與 `balance` 回填初始等級。
  - 更新 `Authenticate`（真人登入）與 `GrantBotRelief`（AI 入桌與四圈結束）：取消 16 局補血門檻，改採 0.95p4 分級補血（`< 基本金額 − 5,000` → 補回基本金額、扣 `補血量 ÷ 10` 經驗值並即時檢核降級）；全服排名之 16 局門檻維持不變。
  - 更新 `SettleHand`、`AdminSetBalance` 與 `AdminSetExp`：於既有原子批次內同步依雙條件重算並寫入 `vip_level`，`SettleHand` 回傳四席之 `OldLevel` 與 `NewLevel`。
- **牌桌、大廳與 TUI 連動（`internal/table`、`internal/lobby`、`internal/tui`、`cmd/qkmj`）**：
  - `Table` 改依 `SettleHand` 回傳之 `OldLevel`/`NewLevel` 觸發 `LevelUpEvent`，`BotReliefEvent` 附帶扣除經驗值與等級變動資訊。
  - `Lobby` 之 `/serv` 與 `/join` 改依帳號持久化 `VIPLevel` 檢查開桌／進桌上限；`AuthOutcome` 傳遞補血金額、扣經驗值與降級資訊。
  - `TUI` 之登入問候、`/stat` 與 AI 救濟通知改顯示帳號實際 `VIPLevel`、該級補血後金額、扣除經驗值與降級提示。

## Capabilities

### New Capabilities

（無新增能力；皆屬既有經濟與 VIP 能力之規則對齊與演化。）

### Modified Capabilities

- `rules/vip-progression`: 補齊六階基本金額與補血門檻、改採雙條件升級／經驗不足降級純函式與原版每局固定 `+10` 經驗值公式、新增純函式分級補血計算，並將開／進桌資格函式改以 `VIPLevel` 為依據。
- `store/account-economy`: 新增 `accounts.vip_level` 遷移與原子更新；將真人登入救濟與 AI 破產救濟對齊 0.95p4 分級補血與扣經驗值規則（取消 16 局限制、即時檢核降級）；`SettleHand`、`AdminSetBalance`、`AdminSetExp` 同步維護 `vip_level`。
- `table/table-actor`: `LevelUpEvent` 改依結算回傳之雙條件 `OldLevel`/`NewLevel` 判定；`BotReliefEvent` 擴充扣經驗值與等級變動欄位。
- `lobby/session-commands`: `/serv` 與 `/join` 改依帳號持久化 `VIPLevel` 驗證底／台門檻；登入結果攜帶分級補血扣經驗值與降級明細。
- `tui/shell-and-inputs`: 登入問候、`/stat` 與 `BotReliefEvent` 系統通知改依持久化 `VIPLevel` 呈現等級、實際補血金額、扣經驗值與降級提示。

## Impact

- **Affected Packages**: `internal/rules`, `internal/store` (含 `migrations/004_vip_level.sql`), `internal/table`, `internal/lobby`, `internal/tui`, `cmd/qkmj`。
- **Architecture Invariants**: 嚴格維持 `internal/store` 不匯入任何 `internal/*` 套件（包含 `internal/rules`）；`cmd/qkmj` 測試將驗證 `store` 與 `rules` 的六階常數零漂移。
- **Compatibility**: `004_vip_level.sql` 對既有 SQLite 與 rqlite 資料庫向下相容；既有 `/serv`、`/join`、`/stat` 與 `mjrec` CLI 指令介面保持完全相容。
