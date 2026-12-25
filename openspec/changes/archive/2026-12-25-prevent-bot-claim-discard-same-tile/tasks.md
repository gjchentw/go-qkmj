# Tasks

## 1. `BoardView.JustClaimedTile` 追蹤（TDD）

- [x] 1.1 RED：在 `internal/bot/state_test.go` 新增測試，驗證自身吃／碰後 `View().JustClaimedTile` 記錄該牌面，於自身出牌、摸牌、開槓或新局重置後清除為 `TileInvalid`（他家吃／碰不影響自身）。
- [x] 1.2 GREEN：在 `internal/bot/types.go` 的 `BoardView` 新增 `JustClaimedTile rules.Tile`，並在 `internal/bot/state.go` 的 `applySelfMeld`、`TileDiscardedEvent`、`TileDrawnEvent` 與 `resetHand` 維護其生命週期。

## 2. 吃／碰評估與候選源頭防堵（TDD）

- [x] 2.1 RED：在 `internal/bot/heuristic_test.go` 新增表驅動測試，涵蓋：(a) 手持 3 張同牌暗刻（含役牌、聽牌、他家立直不槓情境）不選 `ClaimPong` 且 `BuildClaimRequest` 排除 `claim_pong`；(b) 手持完整順子吃同張（如 `345萬` 吃 `4萬`）不選 `ClaimChow` 且排除無效食替選項；(c) 正常可降向聽的吃／碰不受影響。
- [x] 2.2 GREEN：在 `internal/bot/heuristic.go` 實作 `bestDiscardShantenExcluding` 與暗刻碰牌／同張食替過濾，更新 `evaluatePongClaimGain`、`evaluateChowClaimGain`、`decideChowChoice`、`BuildClaimRequest` 與 `buildClaimChowOptions`。

## 3. 棄牌雙重防呆（TDD）

- [x] 3.1 RED：在 `internal/bot/heuristic_test.go` 新增測試，驗證 `JustClaimedTile` 有效且尚有其他手牌時，`BuildDiscardRequest` 與 `HeuristicPolicy.decideDiscard` 皆排除 `JustClaimedTile`；手牌全為同張的極端情境仍回傳合法棄牌。
- [x] 3.2 GREEN：在 `internal/bot/heuristic.go` 的 `BuildDiscardRequest` 與 `HeuristicPolicy.decideDiscard` 實作 `hasAlternativeDiscard` 與 `JustClaimedTile` 過濾。

## 4. 驗證與 Pre-Archive Gate

- [x] 4.1 執行 `make test-race`，確認所有單元與整合測試（含真實 4 家牌桌測試）通過。
- [x] 4.2 執行 `make check && GOWORK=off make check` 與 `openspec validate prevent-bot-claim-discard-same-tile --strict`，並完成五軸程式碼審查。
