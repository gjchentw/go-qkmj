# Design

## Context

詳見 [proposal.md](proposal.md)。本變更在 `internal/bot` 既有的事件流（`StateTracker`）、心情系統（`moodTracker`）、非同步聊天佇列（`banterLoop`）與安全提示詞組裝器（`BuildBanterPrompts`）之上，針對 `HandEndedEvent` 胡牌結算補齊勝負關係人篩選、單項 `>= 2` 台高台番種與門清／戲劇亮點萃取、針對特殊台／牌型／戲劇狀況之勝負情緒對齊，以及結算護欄加權。

## Goals / Non-Goals

**Goals:**
- 放槍／搶槓／七搶一時，僅贏家與放槍／被搶者發言，旁觀 AI 靜默。
- 自摸／八仙過海時，贏家（若為 AI）加上最多 1 名確定性指派的付錢輸家 AI 發言，且輸家語氣與心情真實反映「被自摸付錢」。
- 單項番種 `Fan.Points >= 2` 視為高台／代表牌型亮點，同時區分「門清（不吃不碰藏牌偷胡）」與「門清自摸（不求人一摸三）」，並涵蓋最後一張（海底摸月／河底撈魚）、槓上開花、搶槓胡、天地人胡／天聽、七搶一／八仙過海、高連莊與大牌（`>= 5`）／超級大牌（`>= 8`）。
- 提示詞明確引導 AI 直接針對特殊台、牌型、門清或戲劇狀況從自身勝負立場做出情緒評論，而非泛泛套話。
- 勝負關係人結算繞過中盤冷卻與每局上限；命中上述任一張力時觸發率提升至 `>= 0.90`，純 0–1 台普通屁胡維持一般自然機率，並嚴格遵守靜音與 `banterProbability == 0` 關閉護欄。

**Non-Goals:**
- 不新增外部設定旗標或環境變數；不修改 `internal/rules`、`internal/table` 或 `GoogleClient` HTTP 介面。
- 不突破 `SystemInstruction <= 380` 字元上限（所有新增上下文與聚焦指令皆置於 `userPrompt` 與 `MoodHint`）。
- 不更動臭莊（流局 `Reason.IsDraw()`）既有行為。

## Decisions

### 1. 勝負關係人判定與自摸確定性單一輸家代表（`internal/bot/state.go` + `bot.go`）
- `StateTracker.IsDesignatedAllPayLoser(winner rules.Seat) bool`：從 `s.SeatedBotSeats()` 過濾掉 `winner` 得付錢 AI 列表 `payingBots`；若為空回傳 `s.seat != winner`，否則以 `(s.handSeq + uint64(winner)) % uint64(len(payingBots))` 選出唯一一位付錢輸家代表。
- `buildHandEndedBanter`：
  - `score.Winner == tracker.seat` → `BanterTriggerHandWon`
  - `!score.WinKind.IsAllPay() && score.Payer == tracker.seat` → `BanterTriggerHandDealtIn`
  - `score.WinKind.IsAllPay() && score.Winner != tracker.seat` → 僅 `tracker.IsDesignatedAllPayLoser(score.Winner)` 時建立 `BanterTriggerHandLost`（`AllPayLoss: true`）
  - 其餘旁觀 AI → 回傳 `false` 不建立 job。

### 2. 高台（`Fan.Points >= 2`）、門清與戲劇亮點萃取（`internal/bot/bot.go` + `types.go` + `banter.go`）
- 新增純函式 `extractWinHighlights(score *rules.ScoreResult, dealerStreak int) (topFan string, highlights []string, dramatic bool)`：
  - 複製並依 `Points` 降序排列番種（同分時優先戲劇／牌型番種於基礎番種如莊家／自摸），供 `formatScoreFanDetail` 列出前 5 項不截斷高台番種。
  - 若最高番種 `Points >= 2`，設 `topFan = fmt.Sprintf("%s（%d台）", best.Name, best.Points)` 並標記 `dramatic = true`（`FanRiichi` 顯示名統一在地化為「聽牌」）。
  - 掃描 `score.Fans` 依戲劇性優先序收集亮點標籤（去重且精簡控制上限最多 4 項以節省 token）：
    - `FanHeavenlyWin`／`FanEarthlyWin`／`FanHumanWin`／`FanTianTing` → `天胡`／`地胡`／`人胡`／`天聽`
    - `FanEightImmortals`／`FanSevenRobOne` → `八仙過海`／`七搶一`
    - `FanLastTileSelfDraw` → `海底摸月（最後一張自摸）`
    - `FanLastTileDiscard` → `河底撈魚（最後一張放槍）`
    - `FanKongFlowerWin` → `槓上開花`
    - `FanRobKong` → `搶槓胡`
    - `FanConcealedSelfDraw` → `門清自摸（不求人一摸三）`
    - `FanConcealed` → `門清（不吃不碰藏牌偷胡）`
    - 若最高台番種 `Points >= 2` 且非上述已列項目（如清一色、碰碰胡、混一色、平胡、全求人、三暗刻、一條龍、連莊拉莊等），納入 `topFan` 作為高台牌型焦點。
    - 總台數：`TotalFan >= 8` → `超級大牌（%d台）`；`TotalFan >= 5` → `大牌高台（%d台）`。
    - 高連莊：`dealerStreak >= 2` → `連莊高壓（連%d）`。
  - 凡命中任一戲劇／門清番種、`Points >= 2` 高台番種、`TotalFan >= 5` 或 `dealerStreak >= 2`，即設 `dramatic = true`。
- `BanterContext` 新增公開欄位 `TopFan string`、`WinHighlights []string`、`AllPayLoss bool`。
- `buildBanterUserPrompt`：
  - 若 `TopFan != ""` 或 `len(WinHighlights) > 0`，輸出 `焦點：...` 行；
  - 結算且有焦點時，結尾收尾指示改為「請緊扣焦點中的特殊台、牌型或戲劇狀況，從自身勝負立場回一句不重複的自然短話：」，強制模型對亮點做出具體情緒反應。
- `PickBanterMoodWithState`／`banterTriggerDescription`：
  - 依 `BanterTriggerHandWon`、`BanterTriggerHandDealtIn` 與 `BanterTriggerHandLost`（搭配 `AllPayLoss`）及是否具戲劇亮點，提供貼合立場的戲劇情緒切入池（贏家炫耀／驚呼神摸／得意門清偷胡；放槍者拍腿崩潰／無奈點到大牌或河底；被自摸輸家躺槍買單／感嘆門清一摸三或海底絕殺）。

### 3. 勝負關係人結算放寬與戲劇加權（`internal/bot/bot.go`）
- `banterJob` 新增 `bypassHandLimit bool` 與 `probFloor float64`。
- 勝負關係人結算 job 設定 `bypassCooldown: true`、`bypassHandLimit: true`；若 `dramatic == true` 則設 `probFloor: 0.90`，否則 `probFloor: 0`（純 0–1 台普通屁胡維持一般 `effectiveBanterProbability` 自然機率）。
- `allowBanterJob` 仍嚴格先檢查 `isJobStale`（含 `muted`）與 `baseProb <= 0`（回傳 `false`）。

### 4. `moodTracker.onHandEnded` 自摸輸家與戲劇原因對齊（`internal/bot/mood.go`）
- 補上 `case e.Score.WinKind.IsAllPay():` 分支（於 `Winner == selfSeat` 之後）：`TotalFan >= 5` 扣 `-32`（被自摸大牌買單），其餘扣 `-22`（被自摸躺槍）。
- 贏家／放槍者／被自摸輸家若命中戲劇亮點（如海底／河底、槓上開花、搶槓、門清自摸、門清或單項 `>= 2` 台代表牌型），於 `Reason` 自然融入該情境，讓 `內心情緒` 與 `焦點` 一致。

## Risks / Trade-offs

- **[高台門檻 `Fan.Points >= 2` 加上門清會讓較多有牌型的胡牌達到 90% 評論率]** → 因已同時限制放槍僅贏家＋放槍者、自摸僅贏家＋1 名確定性輸家代表，每局結算最多 1–2 句且皆為直接當事人針對具體牌型／戲劇事件互動，反而更接近真人牌桌體感且絕不洗版。
