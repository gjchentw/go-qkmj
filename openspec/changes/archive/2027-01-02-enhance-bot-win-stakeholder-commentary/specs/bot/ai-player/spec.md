## ADDED Requirements

### Requirement: 胡牌勝負關係人精準觸發與自摸防洗版協調
當牌局發生胡牌結算（`HandEndedEvent{Reason: HandEndWin}` 且 `Score != nil`）時，`internal/bot` SHALL 僅由勝負關係人建立結算評論工作：放槍／搶槓／七搶一（`!Score.WinKind.IsAllPay()`）時僅贏家與放槍／被搶者觸發，旁觀 AI MUST NOT 發話；自摸／八仙過海（`Score.WinKind.IsAllPay()`）時由贏家（若為 AI）與最多 1 名由 `StateTracker.IsDesignatedAllPayLoser(Score.Winner)` 確定性選出之付錢輸家 AI 發言。勝負關係人結算評論 SHALL 繞過一般中盤冷卻與每局上限，命中單項 `>= 2` 台番種、門清／門清自摸、戲劇胡牌情境、高連莊或大牌高台（`TotalFan >= 5`）時提高觸發率（至少 `0.90`），純 0–1 台普通屁胡維持一般自然機率，且一律 MUST 嚴格遵守整桌靜音與 `banterProbability == 0` 停用護欄。

#### Scenario: 放槍時僅贏家與放槍者 AI 評論且旁觀 AI 保持靜默
- **WHEN** 牌桌由玩家 A 胡玩家 B 放槍（`WinDiscard`），且同桌有旁觀 AI（玩家 C、玩家 D）
- **THEN** 贏家（若為 AI）建立 `BanterTriggerHandWon`、放槍者（若為 AI）建立 `BanterTriggerHandDealtIn` 評論工作；旁觀 AI C 與 D 不建立胡牌結算評論工作

#### Scenario: 自摸時贏家與確定性單一付錢輸家 AI 評論不洗版
- **WHEN** 牌桌發生自摸（`WinSelfDraw`）或八仙過海（`WinEightImmortals`），且場上有 3 名付錢的 AI 輸家
- **THEN** 僅由 `IsDesignatedAllPayLoser(winner)` 確定性選出之 1 名付錢輸家 AI 建立 `BanterTriggerHandLost`（`AllPayLoss: true`）評論工作，其餘 2 名付錢 AI 保持靜默

#### Scenario: 勝負關係人於高台／門清／戲劇結算繞過冷卻與上限，普通小胡維持自然機率
- **WHEN** 某 AI 在本局已達 `maxBanterPerHand` 且仍在 `banterCooldown` 內，隨後成為含單項 `>= 2` 台番種（如平胡／碰碰胡）、門清或槓上開花胡牌之贏家或放槍者；另測試純 0–1 台普通屁胡
- **THEN** 未靜音且 `banterProbability > 0` 時，兩者皆繞過中盤冷卻與每局上限，其中具特殊台／門清／戲劇張力者套用高觸發機率（`>= 0.90`）、純 0–1 台普通屁胡維持依角色話量調節之自然機率；整桌靜音或 `banterProbability == 0` 時仍嚴格阻擋不發話

### Requirement: 高台番種（>= 2 台）、門清與戲劇性胡牌亮點之勝負情緒評論
`internal/bot` SHALL 從 `ScoreResult` 依番種台數降序整理主要番種以保留最高台代表番種不遭截斷，將單項 `Fan.Points >= 2` 視為高台／代表牌型亮點，並納入且區分門清張力（`FanConcealed` 門清藏牌偷胡、`FanConcealedSelfDraw` 門清自摸不求人一摸三）與戲劇情境（海底摸月／河底撈魚最後一張、槓上開花、搶槓胡、天胡／地胡／人胡／天聽、七搶一／八仙過海、高連莊與總台數 `>= 5` 大牌／`>= 8` 超級大牌）。提示詞焦點欄、情緒角度、結算收尾指示與 `moodTracker.onHandEnded` SHALL 明確區分贏家、放槍者與被自摸付錢輸家三種立場，引導 AI 針對特殊台、牌型、門清或戲劇狀況做出具體情緒反應，且被自摸付錢輸家 MUST 呈現實質負向心情與對應輸家語氣，絕不誤稱「慶幸沒放槍」。

#### Scenario: 單項 >= 2 台代表番種、門清與海底／槓上開花明確呈現在提示詞並引導針對焦點反應
- **WHEN** 牌局以超過 5 項番種且含單項 `>= 2` 台番種（如清一色 8 台或平胡 2 台）、門清／門清自摸，搭配海底摸月（`FanLastTileSelfDraw`）或槓上開花（`FanKongFlowerWin`）胡牌結算
- **THEN** 結算摘要依台數降序保留最高台代表番種不遭截斷，提示詞清楚標註「最高台」、門清張力與對應戲劇亮點，並要求從贏家或輸家立場直接針對該特殊台／牌型／戲劇狀況做出情緒評論

#### Scenario: 被自摸付錢輸家的心情與語氣真實反映輸局而非慶幸沒放槍
- **WHEN** 他家自摸或八仙過海胡牌使 AI 付錢輸局
- **THEN** `moodTracker.onHandEnded` 對該 AI 施加實質負向心情波動（大牌扣幅更深），且該 AI 的情境摘要、情緒切入角度與心情原因均反映被自摸付錢之無奈／懊惱，絕不出現「慶幸沒放槍」字樣
