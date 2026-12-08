# rules/claim-arbitration Spec Delta

## MODIFIED Requirements

### Requirement: QKMJ 0.95m 嚴格過水規則
玩家可胡而未胡（含放槍、搶槓與自摸，不論選無或改選他項）時，系統 SHALL 使該家進入過水並私下通知（`PassedWinChangedEvent{Passed: true}`）：過水期間不提供任何胡牌選項（含自摸），且不得宣告聽牌。非立直玩家於後續摸或補進任一張非花牌時，該張牌 MUST NOT 提供自摸，且系統 SHALL 隨即解除過水並私下通知（`PassedWinChangedEvent{Passed: false}`）；摸到花牌不解除過水。已宣告聽牌者一旦放棄胡牌成為相公，過水 MUST 維持永久不解除至本局結束。花牌宣告不適用過水。

```mermaid
stateDiagram-v2
  state "正常（可以胡）" as Normal
  state "過水（不提供胡與宣告聽牌）" as Passed
  state "相公（立直後永久不能胡）" as Dead
  [*] --> Normal : 每局開始
  Normal --> Passed : 非立直者可胡而未胡 / 私有告知過水
  Normal --> Dead : 已宣告聽牌者可胡而未胡 / 私有告知相公
  Passed --> Passed : 摸到花牌
  Passed --> Normal : 摸或補到任一非花牌（該張不自摸）/ 私有告知解除
  Dead --> Dead : 後續摸牌皆不解除
```

#### Scenario: 放棄放槍或自摸後過水持續至摸到不可胡之非花牌
- **WHEN** 非立直玩家放棄對家點炮進入過水，先摸到花牌「春１」，補進一張無法胡之非花牌
- **THEN** 摸到花牌時過水尚未解除；補進不可胡之非花牌時私下通知 `PassedWinChangedEvent{Passed: false}` 解除過水

#### Scenario: 過水中摸到原本可胡之非花牌不提供自摸並立即解除過水
- **WHEN** 非立直玩家放棄對家點炮進入過水，下一輪摸到原本可自摸之非花牌並打出，隨後他家再打出聽牌
- **THEN** 摸到該張可胡非花牌時不提供自摸，且系統立即私下通知 `PassedWinChangedEvent{Passed: false}` 解除過水，故出牌後他家再放槍時可正常宣告胡牌

#### Scenario: 立直後過水永久無法再胡
- **WHEN** 已宣告聽牌玩家放棄一次放槍、搶槓或自摸機會進入相公狀態，後續再摸到非花牌與可胡之牌
- **THEN** 系統私下送出 `PassedWinChangedEvent{Passed: true}`，過水狀態永不解除，本局剩餘回合皆不提供胡牌選項
