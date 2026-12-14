## ADDED Requirements

### Requirement: 羅盤即時計時僅於主動思考階段累加並與後端對齊
打牌畫面羅盤的即時思考計時 MUST 僅於主動思考階段（`PhaseWaitSelfDeclare` 或 `PhaseWaitDiscard` 且無疊加層）替 `CurrentTurn` 累加經過秒數；於 `PhaseWaitClaims`、`PhaseWaitChowChoice` 與 `PhaseWaitDraw` 期間 MUST 凍結四家顯示為累計值，羅盤中央風位反白維持跟隨 `CurrentTurn`。收到 `DiscardedEvent` 須立即同步累計值並凍結，且快照累計值更新或切換主動思考階段時 MUST 重設起點，避免重複計算或倒跳。

#### Scenario: 丟牌後等待他家回應時丟牌者秒數立即凍結
- **WHEN** 某座位丟牌送出 `DiscardedEvent` 且快照 `TurnPhase` 為 `PhaseWaitClaims`（或尚未收到最新快照前），之後時鐘前進 5 秒而尚無人回應
- **THEN** 四家羅盤計時皆維持累計值，丟牌者秒數不再跳動，羅盤中央風位反白仍停在 `CurrentTurn`

#### Scenario: 等待摸牌期間凍結且摸進牌後才重新起算
- **WHEN** 無人宣告而回合轉至下家進入 `PhaseWaitDraw`，時鐘前進 4 秒後下家摸進牌進入 `PhaseWaitDiscard`，再過 3 秒
- **THEN** `PhaseWaitDraw` 的 4 秒內下家計時維持原累計值；摸進牌後經過 3 秒時下家顯示為原累計值加 3 秒

#### Scenario: 摸牌後自宣告選單到出牌連續跳秒且無重複計算
- **WHEN** 玩家摸進牌進入 `PhaseWaitSelfDeclare` 經過 4 秒後選擇「過」，收到後端已累加 4 秒之快照進入 `PhaseWaitDiscard`，再經過 3 秒
- **THEN** 期間計時平滑顯示 `+4s` 與 `+7s`，不發生雙重累加（不會跳成 `+11s`）亦不倒跳

#### Scenario: 他家吃碰後計時改由宣告者重新起算
- **WHEN** 他家完成吃或碰進入 `PhaseWaitDiscard`，之後時鐘前進 3 秒
- **THEN** 宣告者羅盤計時自其累計值起算增加 3 秒，原丟牌者與其他座位維持不變
