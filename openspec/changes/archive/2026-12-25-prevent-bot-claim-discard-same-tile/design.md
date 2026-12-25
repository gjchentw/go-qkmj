# Design

## Context

`internal/rules` 遵循原版 QKMJ 台灣十六張麻將規則，並未在規則層禁止吃／碰後打出同一張牌。因此若要杜絕 AI 出現「吃 `T` 丟 `T`」或「手有三張 `T` 硬碰再丟第 4 張 `T`」的怪異行為，應在 `internal/bot` 的兩個決策階段同時防堵：
1. **鳴牌階段（Claim）**：從源頭排除無效的「碰 3 丟 1」與「靠丟同張換來的吃牌」。
2. **棄牌階段（Discard）**：追蹤剛吃／碰的牌面 `JustClaimedTile`，確保只要手牌還有其他合法牌面，不論是本機啟發式或遠端 Gemini Decision API 都絕不選出同張丟回。

## Goals / Non-Goals

**Goals:**
- 零修改 `internal/rules`，不影響人類玩家或既有規則測試。
- 同時保護本機 `HeuristicPolicy` 與遠端 `GoogleClient`（Decisions API）兩條決策路徑。
- 維持邊界安全：若極端情況下手牌只剩與 `JustClaimedTile` 相同之牌（無其他合法牌），仍保留該選項確保永不卡局或送出非法動作。
- 不引入任何全域狀態，純值型別欄位追蹤於既有 `StateTracker` / `BoardView`。

**Non-Goals:**
- 不在規則層新增食替禁令。
- 不禁止合法且具戰術價值的「筋食替」（例如手有 `456萬`、吃 `3萬` 改打 `6萬` 以轉張或避放槍）；本次聚焦消除明顯不合理的「同張吃碰丟回」。

## Decisions

### 1. `BoardView.JustClaimedTile` 生命週期
在 `internal/bot/types.go` 的 `BoardView` 新增欄位：
```go
JustClaimedTile rules.Tile
```
於 `internal/bot/state.go` 管理其生命週期：
- **設定**：`applySelfMeld(meld, claimedTile)` 僅在 `meld.Kind == rules.MeldChow || meld.Kind == rules.MeldPong` 且 `claimedTile.Valid()` 時設為 `claimedTile`；若為 `MeldExposedKong`／`MeldConcealedKong`／`MeldAddedKong`（槓後需補牌而非直接丟牌）則清為 `rules.TileInvalid`。
- **清除**：
  - `resetHand()`：清為 `rules.TileInvalid`。
  - 自身出牌（`TileDiscardedEvent` 且 `Seat == s.seat`）：清為 `rules.TileInvalid`。
  - 自身摸牌（`TileDrawnEvent` 且 `Seat == s.seat`）：清為 `rules.TileInvalid`。
- `BoardView` 拷貝時該欄位為值型別，自動隨 `View()` 傳出。

### 2. 鳴牌評估與候選過濾（`internal/bot/heuristic.go`）
- **工具函式**：
  ```go
  func bestDiscardShantenExcluding(concealed []rules.Tile, meldCount int, excluded rules.Tile) (int, bool)
  ```
  枚舉 `concealed` 中不等於 `excluded` 的唯一牌面計算棄牌後最佳向聽數；若全為 `excluded` 或無牌則回傳 `(0, false)`。
- **碰牌防護（`isRedundantPongFromTriplet`）**：
  - 若 `countTileCopies(view.Concealed, trigger) >= 3`：
    - `evaluatePongClaimGain` 直接回傳 `0`（不拆既有暗刻）。
    - `BuildClaimRequest` 跳過加入 `claim_pong` 候選（此時規則層仍會同時提供 `claim_kong` 與 `claim_pass`，AI 可依局況選擇明槓或保留暗刻）。
- **吃牌防護（`evaluateChowClaimGain` & `buildClaimChowOptions`）**：
  - 計算 `nextShanten, ok := bestDiscardShantenExcluding(after, len(view.OwnMelds)+1, trigger)`。
  - 若 `!ok`（吃完手牌只剩 `trigger`）或 `nextShanten >= baseShanten`（不丟回 `trigger` 就完全無法縮短向聽）：
    - `evaluateChowClaimGain` 直接回傳 `0`。
    - 在 `buildClaimChowOptions` 中，若吃完手牌仍含 `trigger` 且「排除 `trigger` 後的最佳向聽」比「允許丟 `trigger` 的最佳向聽」更差（亦即該吃牌仰賴丟回同張 `trigger` 才成立），則不將該選項放入給 Decision API 的候選清單（`claim_pass` 永遠保留）。
  - 同步更新 `decideChowChoice` 使用 `bestDiscardShantenExcluding(..., trigger)` 選擇最佳吃法。

### 3. 棄牌雙重防呆（`BuildDiscardRequest` & `HeuristicPolicy.decideDiscard`）
- 新增輔助函式 `hasAlternativeDiscard(concealed []rules.Tile, excluded rules.Tile) bool`：檢查手牌中是否至少有一張有效非花牌且不等於 `excluded`。
- 在 `BuildDiscardRequest`：若 `!view.SelfRiichi && view.JustClaimedTile.Valid() && hasAlternativeDiscard(view.Concealed, view.JustClaimedTile)`，建構棄牌候選時跳過 `t == view.JustClaimedTile`。
  - 因為 `GoogleClient`（Decisions API）與 `HeuristicPolicy` 都從 `req.Options` 中作閉集合挑選，這道過濾同時保證本機與遠端 AI 都不會打出剛吃／碰的同張！
- 在 `HeuristicPolicy.decideDiscard` 中也額外防禦：若呼叫端手動建構 `DecisionRequest` 未經 `BuildDiscardRequest` 過濾（例如單元測試直接塞入含 `JustClaimedTile` 的 `Options`），只要 `Options` 中還有其他非 `JustClaimedTile` 的一般棄牌選項，則略過 `JustClaimedTile`。

## Risks / Trade-offs

- **既有測試檢查**：需確認 `internal/bot/heuristic_test.go` 與 `bot_test.go` 中是否有刻意測「手有三張碰牌」或「吃完丟同張」的測試案例，若有需依新規格調整並補齊正向／負向案例。
- **極端手牌**：若玩家剛吃／碰完後手牌竟然只剩與 `JustClaimedTile` 相同的牌，`hasAlternativeDiscard` 回傳 `false`，會退回允許打出該牌，絕不會產生空候選清單或 panic。
