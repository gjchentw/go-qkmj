# Tasks

## 1. 結構化 Persona 與 10 位台灣社會原創角色

- [x] 1.1 依 TDD 先於 `internal/bot/banter_test.go` 撰寫失敗測試驗證 `Persona` 結構欄位（`Title`、`Background`、`Personality`、`SpeechStyle`、`Examples` 至少 2 句、正值 `Talkativeness` 涵蓋寡言／適中／健談三層級、防禦性拷貝、`PersonaFor` 回退與零真實公眾人物／品牌名稱），隨後於 `internal/bot/types.go` 與 `internal/bot/banter.go` 實作並執行 `make test-race` 驗證全套綠燈

## 2. 自然台灣社交牌桌提示詞與去梗化情緒池

- [x] 2.1 依 TDD 先於 `internal/bot/banter_test.go` 撰寫失敗測試驗證 `BuildBanterPrompts` 注入完整角色欄位與語氣範例、移除生硬網路梗套話（如「立 Flag」「吃瓜」「開大絕」「捧殺」「演八點檔」「幹話」）、`moodPoolForTrigger` 與 `banterTriggerDescription` 維持自然台灣社交口語且所有既定安全／防注入／不洩牌規則皆存在，隨後更新 `internal/bot/banter.go` 與 `internal/bot/bot.go` 事件摘要並執行 `make test-race` 驗證全套綠燈

## 3. 角色話量傾向機率調節

- [x] 3.1 依 TDD 先於 `internal/bot/bot_test.go` 撰寫失敗測試驗證 `effectiveBanterProbability` 與 `allowBanterJob` 行為（偏寡言 `QKMJ7` 觸發率低於健談 `QKMJ3`、真人搭話 `BanterTriggerHumanChat` 不受 `Talkativeness` 折減、`0.0` 必停用、`1.0` 必觸發、`<= 0` 話量預設 `1.0` 且結果鉗制於 `[0, 1]`），隨後實作於 `internal/bot/bot.go` 並執行 `make test-race` 驗證全套綠燈

## 4. 整合品質門檻與五軸審查

- [x] 4.1 執行完整驗證（`openspec validate refine-ai-personas --strict`、`make check`、`make coverage-check`、`GOWORK=off make check`、`GOWORK=off make coverage-check`）並針對完整 `git diff` 完成五軸程式碼審查（Correctness / Readability / Architecture / Security / Performance），確認零阻塞問題

## Workflow follow-up

- 待使用者審閱完成並確認後，再執行規格同步與歸檔（`openspec-sync-specs` / `openspec-archive-change`）。
