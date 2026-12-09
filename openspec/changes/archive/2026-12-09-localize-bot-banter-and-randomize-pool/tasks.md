# Tasks

## 1. AI 牌桌聊天台灣麻將談話用語規範與防線（`internal/bot`）

- [x] 1.1 （RED → GREEN）於 `internal/bot/banter.go` 強化系統提示詞（`buildBanterSystemPrompt`）之台灣 16 張麻將談話用語規範與禁用非台灣麻將術語清單，並清理 `builtInPersonas` 範例句、`moodPoolForTrigger`、`banterTriggerDescription` 與 `publicTensionSummary` 中所有非台灣用語（立直、鳴牌、牌山、那巡、切等）；同步於 `internal/bot/banter_test.go` 擴充單元測試，驗證全部 10 位角色提示詞、情緒池與情境說明均不含禁用非台灣麻將術語且包含台灣麻將談話用語規範，執行 `go test -race ./internal/bot/...` 通過。
- [x] 1.2 （RED → GREEN）於 `internal/bot/banter.go` 的 `SanitizeBanter` 加入非台灣麻將專用術語靜默過濾（`nonTaiwanMahjongExpr`：立直、鳴牌、副露、放銃、出銃、榮和、點炮、放炮、牌山、牌河、巡目、振聽、役滿、滿貫、跳滿、倍滿、寶牌、點棒、食糊、食胡、截胡、流局滿貫、糊牌），並於 `internal/bot/banter_test.go` 補齊攔截案例與正常台灣口語（如「隨和牌友」「我和牌友」「自摸和連莊」「一番好意」「一切順利」「門清自摸三台」「這把臭莊了」）不誤殺案例，執行 `go test -race ./internal/bot/...` 通過。
- [x] 1.3 （RED → GREEN）更新 `internal/bot/bot.go` 之 `buildRulesBanterJob` 與 `buildHandEndedBanter`（含 `meldActionLabel` helper），讓聽牌（宣告聽牌）、吃碰槓（吃牌／碰牌／明槓／暗槓／加槓）、自摸／搶槓／胡牌／放槍與臭莊（流局）之 `EventSummary` 皆採用道地台灣麻將用語且不出現「立直」「鳴牌」；於 `internal/bot/bot_test.go` 補齊事件摘要驗證測試，執行 `make test-race` 通過。

## 2. 帳號池均勻隨機挑選空閒 AI（`internal/bot/pool.go`）

- [x] 2.1 （RED → GREEN）於 `internal/bot/pool.go` 新增 `WithPoolRNG(src rand.Source) PoolOption`（傳入 `nil` 回傳 `ErrInvalidConfig`）、預設加密隨機初始化 `defaultCryptoSeededPoolRNG()`，並改造 `Pool.reserveAccount` 為「過濾未佔用且未排除之所有空閒候選 → 以 `p.rng.IntN(len(candidates))` 均勻隨機抽取 1 名」；於 `internal/bot/pool_test.go` 新增測試驗證 `WithPoolRNG(nil)` 錯誤、注入確定性 RNG 之非依序隨機挑選、併發 `-race` 零重複、歸還後重新納入隨機候選，以及預設加密隨機來源跨多次開桌不會總是依序產出 `QKMJ0, QKMJ1, QKMJ2`，執行 `make test-race` 通過。

## 3. 全專案品質驗證與審查

- [x] 3.1 執行 `make check`、`make coverage-check`、`GOWORK=off make check` 與架構邊界檢查，確認覆蓋率達標、零 lint 問題且無反向依賴。
- [x] 3.2 對完整 `git diff` 執行 `code-review-and-quality` 五軸審查並解決所有 Critical / High 項目。

## Workflow follow-up

- 審查與品質門檻皆通過後，使用 `openspec-archive-change` 同步主規格並歸檔本變更。
