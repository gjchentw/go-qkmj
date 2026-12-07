# Spec Delta

## ADDED Requirements

### Requirement: 帳號經驗值持久化與原子結算經驗值增量
系統 SHALL 透過向下相容遷移在 `accounts` 表新增 `exp INTEGER NOT NULL DEFAULT 0`（既有帳號從 `0` 起算，SQLite 與 rqlite 皆相容）。`SettleHand` SHALL 於既有原子批次內同步以相對增量 `exp = exp + ?` 更新四家（真人與 AI 一視同仁）經驗值，驗證每席 `ExpDelta >= 0` 且和局 MUST 要求 `ExpDelta == 0`，並於落盤成功後回傳四席之 `OldExp` 與 `NewExp` 供上層即時判定升等。重複 `HandID` 遭冪等拒絕時 MUST 不異動經驗值。

#### Scenario: 胡牌結算原子累加四家（含 AI）經驗值並回傳結算前後經驗值
- **WHEN** 節點以唯一 `hand_id` 結算一局胡牌（含真人與 `QKMJ0`，`ExpDelta` 分別為 `15`、`5`、`10`、`10`）
- **THEN** 四家 `exp` 依相對增量原子累加、`SettleHand` 回傳四席精確之 `OldExp`/`NewExp`，且重複送入相同 `hand_id` 遭拒而不二次累加

#### Scenario: 和局含非零經驗值或任一席為負數經驗值遭拒絕
- **WHEN** 呼叫 `SettleHand` 結算和局時帶入 `ExpDelta=5`，或胡牌結算任一席帶入 `ExpDelta=-5`
- **THEN** 系統回傳 `ErrInvalidSettlement`，四家餘額與 `exp` 皆不變動
