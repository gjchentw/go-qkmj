# Proposal

## Why

目前當牌局有人胡牌（`HandEndedEvent`）時，AI 玩家的結算評論存在三個體驗落差：
1. **勝負關係人定位不精準**：放槍／搶槓時，未參與輸贏的兩家旁觀 AI 也會搶話；相反地，遇到自摸／八仙過海（三家都付錢）時，`Score.Payer` 為空導致實際付錢的輸家 AI 誤落入「慶幸沒放槍」的旁觀者語氣與低幅心情扣分（`-8`）。
2. **未聚焦高台番種（單項 `>= 2` 台）、門清與戲劇性胡牌情境**：`formatScoreFanDetail` 僅依序截前 5 個番種，容易截斷最高台數的代表牌型（如平胡、全求人、門清自摸、碰碰胡、混一色、清一色、大三元、連莊拉莊），且提示詞與情緒角度未針對單項 `>= 2` 台特殊番種、「門清／門清自摸」「海底摸月／河底撈魚（最後一張）」「槓上開花」「搶槓胡」「天胡／地胡／人胡／天聽」「七搶一／八仙過海」「高連莊」等戲劇狀況引導 AI 依自身勝負立場做出具體情緒反應。
3. **勝負關係人容易因一般閒聊冷卻或上限而失聲**：結算評論與一般中盤閒聊共用 25 秒冷卻、每局 2 句上限與 45% 機率，導致大牌、門清偷胡、海底絕殺或槓上開花時，真正贏牌或輸錢的 AI 常保持靜默。

## What Changes

- **勝負關係人發言篩選與自摸確定性單一代表（`internal/bot/state.go`、`internal/bot/bot.go`）**：
  - 放槍／搶槓／七搶一（`!WinKind.IsAllPay()`）：僅贏家（`Winner == self`）與放槍／被搶者（`Payer == self`）兩名勝負關係人可觸發胡牌結算評論；其餘兩名旁觀 AI 靜默不搶戲。
  - 自摸／八仙過海（`WinKind.IsAllPay()`）：贏家（若為 AI）加上**最多 1 名**由 `StateTracker.IsDesignatedAllPayLoser(winner)` 依公開狀態確定性指派的付錢輸家 AI 發言（避免三家 AI 同時洗版），其餘付錢 AI 不重複發話。
- **高台番種（單項 `Fan.Points >= 2`）、門清與戲劇亮點萃取（`internal/bot/bot.go`、`internal/bot/types.go`、`internal/bot/banter.go`）**：
  - 從 `rules.ScoreResult` 依台數降序排列主要番種，明確標示單項 `>= 2` 台之最高台代表番種（如 `清一色（8台）`、`碰碰胡（4台）`、`門清自摸（3台）`、`平胡（2台）`、`全求人（2台）`、`連2拉2（4台）`），並於總台數 `>= 5` 標示「大牌高台」、`>= 8` 標示「超級大牌」。
  - 納入並區分兩種門清戲劇張力：`FanConcealed`（門清：全程不吃不碰藏牌偷胡）與 `FanConcealedSelfDraw`（門清自摸：不求人一摸三台）。
  - 偵測並標註戲劇胡牌情境：`FanLastTileSelfDraw`（海底摸月／胡最後一張）、`FanLastTileDiscard`（河底撈魚／最後一張放槍）、`FanKongFlowerWin`（槓上開花）、`FanRobKong`（搶槓胡）、`FanHeavenlyWin`／`FanEarthlyWin`／`FanHumanWin`／`FanTianTing`（天胡／地胡／人胡／天聽）、`FanSevenRobOne`／`FanEightImmortals`（七搶一／八仙過海）與高連莊（`DealerStreak >= 2`）。
  - 擴充 `BanterContext`（`TopFan`、`WinHighlights`、`AllPayLoss`）與 `BuildBanterPrompts`／`PickBanterMoodWithState`，明確引導 AI 針對焦點中的特殊台、牌型、門清或戲劇狀況，從自身贏家／放槍／被自摸立場做出具體情緒評論（避免泛泛套話，且修正自摸輸家不再誤稱「慶幸沒放槍」）。
- **勝負關係人專屬結算放寬與戲劇加權（`internal/bot/bot.go`）**：
  - 勝負關係人的胡牌結算評論可繞過一般中盤冷卻（`banterCooldown`）與每局上限（`maxBanterPerHand`），仍嚴格遵守整桌靜音（`muted`）與 `banterProbability == 0` 停用護欄。
  - 凡命中單項 `>= 2` 台番種、門清／門清自摸、任一戲劇胡牌情境、高連莊或大牌高台，將勝負關係人有效觸發率提升至 `>= 0.90`；純 0–1 台無特殊張力的普通屁胡則維持依角色 `Talkativeness` 調節之自然機率。
- **自摸／戲劇胡牌心情追蹤對齊（`internal/bot/mood.go`）**：
  - 修正 `moodTracker.onHandEnded`，區分「被自摸／八仙過海付錢輸家」與「放槍旁觀者」：自摸輸家承受實質負向心情波動（大牌扣幅更深），不再誤記「慶幸沒放槍」；戲劇性贏牌／放槍／自摸亦反映在 `Reason` 中。

## Capabilities

### New Capabilities

（無新增獨立 capability）

### Modified Capabilities

- `bot/ai-player`: 新增胡牌勝負關係人精準觸發（含自摸單一輸家代表）、單項 `>= 2` 台高台番種與門清／戲劇情境結構化提示、針對特殊台／牌型／戲劇狀況之勝負立場情緒評論與結算放寬／戲劇加權護欄，並同步修正自摸輸家心情波動追蹤。

## Impact

- 影響套件：`internal/bot`（`types.go`、`state.go`、`mood.go`、`banter.go`、`bot.go` 及對應單元測試）。
- 嚴格遵守架構不變量：完全不存取 `internal/table` 內部或任何隱藏資訊，僅消費公開 `rules.HandEndedEvent`（`ScoreResult`）；不更動 `internal/rules`、`internal/table` 或外部 API 契約。
