## ADDED Requirements

### Requirement: 禁止 AI 吃碰後打同張（防無效鳴牌與食替）
`internal/bot` SHALL 僅於 AI 決策層防堵吃／碰後打出同張牌，不修改 `internal/rules`：手牌已持有三張同牌（暗刻）時，AI MUST NOT 選擇 `ClaimPong`（想槓走 `ClaimKong`，不槓走 `ClaimPass`）；吃牌評估 MUST 排除丟回剛吃同張 `trigger` 計算向聽進展，無效同張食替不納入候選。`StateTracker` SHALL 於 `BoardView.JustClaimedTile` 記錄剛吃／碰之牌面（出牌、摸牌、開槓或新局即清除），且 `BuildDiscardRequest` 與 `HeuristicPolicy` 在尚有他牌可打時 MUST 排除丟回該同張。

#### Scenario: 手持暗刻遇到第 4 張時不拆暗刻硬碰再丟回
- **WHEN** AI 手牌已持有三張同牌（如三張紅中或三張五萬），他家打出第 4 張並提供 `ClaimPong`、`ClaimKong`、`ClaimPass`
- **THEN** `BuildClaimRequest` 不將 `claim_pong` 列為候選且 `HeuristicPolicy` 不會選擇 `ClaimPong`，避免碰後把第 4 張孤張立刻丟出

#### Scenario: 吃牌若須丟回同張才不退步則拒絕吃牌
- **WHEN** AI 手牌已含完整順子（如三四五萬），上家打出四萬提供 `ClaimChow`
- **THEN** `evaluateChowClaimGain` 以排除丟回四萬計算向聽後回傳 `0`，且 `BuildClaimRequest` 不納入仰賴丟回四萬之無效吃牌選項

#### Scenario: 剛吃碰後棄牌於尚有他牌時絕不丟回同張且極端單牌仍合法
- **WHEN** AI 完成自身吃牌或碰牌進入棄牌階段，`BoardView.JustClaimedTile` 為該吃／碰牌面；另測試手牌僅剩與 `JustClaimedTile` 相同牌面之極端情況
- **THEN** 尚有其他合法手牌時，`BuildDiscardRequest` 與 `HeuristicPolicy` 皆排除 `JustClaimedTile`；手牌僅剩同張時仍保留合法棄牌選項且出牌後清除 `JustClaimedTile`
