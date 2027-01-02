# Tasks

## 1. 自摸確定性輸家代表與心情系統對齊（Go TDD）

- [x] 1.1 先於 `internal/bot/state_test.go` 與 `internal/bot/mood_test.go` 撰寫失敗測試（RED）：驗證 `StateTracker.IsDesignatedAllPayLoser(winner)` 在多名 AI 在席時僅確定性選出 1 名付錢輸家且絕不選中贏家，以及 `moodTracker.onHandEnded` 針對自摸／八仙過海付錢輸家給予實質負向心情波動（不再誤稱「慶幸沒放槍」）並對戲劇贏牌／放槍／自摸反映對應原因；再實作 `internal/bot/state.go` 與 `internal/bot/mood.go`，執行 `make test-race` 驗證轉綠（GREEN）

## 2. 高台番種（>= 2 台）、門清、戲劇亮點與勝負情緒提示詞（Go TDD）

- [x] 2.1 先於 `internal/bot/banter_test.go` 撰寫失敗測試（RED）：驗證 `BanterContext` 的 `TopFan`、`WinHighlights`、`AllPayLoss` 在 `BuildBanterPrompts` 正確輸出焦點欄位與「針對特殊台／牌型／戲劇狀況從勝負立場反應」收尾指示，且維持 `SystemInstruction <= 380` 字元；驗證 `PickBanterMoodWithState`／情境描述針對贏家、放槍者與被自摸輸家（含門清／門清自摸／海底／槓上開花／高台）輸出貼合勝負立場的戲劇情緒角度（被自摸輸家不出現「慶幸沒放槍」）；再更新 `internal/bot/types.go` 與 `internal/bot/banter.go`，執行 `make test-race` 驗證轉綠（GREEN）

## 3. 勝負關係人結算觸發、番種降序與放寬／戲劇加權護欄（Go TDD）

- [x] 3.1 先於 `internal/bot/bot_test.go` 新增並更新測試（RED）：驗證（1）放槍／搶槓時僅贏家與放槍者觸發評論、旁觀 AI 不建立 `banterJob`；（2）自摸／八仙過海時僅贏家與 `IsDesignatedAllPayLoser` 選中之 1 名付錢輸家 AI 觸發且 `AllPayLoss == true`；（3）`extractWinHighlights` 與 `formatScoreFanDetail` 依台數降序保留最高台番種不遭截斷，正確識別單項 `>= 2` 台高台番種、門清／門清自摸與最後一張／槓上開花／搶槓／天地人胡等戲劇張力；（4）勝負關係人結算繞過 `banterCooldown` 與 `maxBanterPerHand`，有特殊台／門清／戲劇張力時套用高觸發機率（`>= 0.90`）、純 0–1 台普通屁胡維持自然機率，且整桌靜音與 `banterProbability == 0` 仍嚴格阻擋
- [x] 3.2 實作 `internal/bot/bot.go` 之 `extractWinHighlights`、番種降序排序、`buildHandEndedBanter` 勝負關係人篩選與 `allowBanterJob` 結算放寬／戲劇機率加權，執行 `make test-race` 驗證全套測試轉綠（GREEN）

## 4. 整合驗證與封存前檢查

- [x] 4.1 執行 `make check` 與 `GOWORK=off make check`，確認格式、靜態檢查、lint 與測試覆蓋率（含 `-race`）皆全數通過
- [x] 4.2 針對完整 `git diff` 執行五軸程式碼審查（Correctness、Readability、Architecture、Security、Performance）並解決所有 Critical／High 發現

## Workflow follow-up

- 審查與驗證全數通過後執行 `openspec archive enhance-bot-win-stakeholder-commentary --yes` 封存並同步主規格。
