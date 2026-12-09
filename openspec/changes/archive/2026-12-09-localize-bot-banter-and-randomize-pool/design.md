# Design

## Context

`internal/bot` 負責管理 `QKMJ0`–`QKMJ9` AI 帳號池（`Pool`）與牌桌聊天幹話生成（`banter.go`、`bot.go`、`google.go`）。現況有兩項可明確歸因於 `internal/bot` 內部的行為缺口（詳見 [proposal.md](proposal.md)）：

1. **非台灣麻將用語滲漏**：`banter.go` 與 `bot.go` 在系統／使用者提示詞、角色範例與事件摘要中使用了「立直」「鳴牌」「牌山」「那巡」「切」等日麻詞彙，且缺乏「必用台灣麻將談話用語／禁用非台灣麻將術語」的明確系統規則與輸出過濾防線。
2. **依序召喚 AI**：`Pool.reserveAccount` 以 `for _, acc := range p.accounts` 線性取第一筆空閒帳號，導致每次新桌總是依序召喚 `QKMJ0` → `QKMJ1` → `QKMJ2`。

架構邊界約束（`AGENTS.md`）：
- `internal/bot` 僅得匯入 Go 標準函式庫、`internal/rules` 與 `internal/table`，不得新增外部依賴或可變全域狀態。
- `Pool` 會在多桌併發環境下被 `Table` Actor 呼叫，所有共享狀態與 RNG 存取必須在 `-race` 下完全安全。
- `DecisionPolicy`（`gemini-decision-1`）送往外部決策引擎之英文規則提示與 `有他家已宣告立直` 等內部標籤不對玩家顯示且已有既有規格測試鎖定，本設計不更動決策提示層。

## Goals / Non-Goals

**Goals:**
- 以「上游乾淨提示詞 ＋ 明確台灣麻將詞彙規範 ＋ 下游確定性術語防線」三層機制，確保 AI 玩家在牌桌聊天只使用道地台灣 16 張麻將談話用語。
- 讓 `Pool.AcquireBot` 在任何桌數、任何佔用與排除組合下，皆以均勻隨機分布自當前空閒 AI 挑選 1 名，不依序配發，同時保有零重複、歸還重用與可測試性。
- 維持 100% 向後相容：`cmd/qkmj` 及既有 `table.BotFactory` 呼叫端不需修改即可自動套用隨機挑選。

**Non-Goals:**
- 不修改 `internal/rules` 規則事件型別名稱（如 `RiichiDeclaredEvent`）或 `internal/rules/scoring.go` 既定計台名稱（如 `FanRiichi`）。
- 不修改 `internal/bot/google.go` 與 `internal/bot/heuristic.go` 供 `gemini-decision-1` 使用之內部決策提示與字面（該層不向玩家顯示）。
- 不更改帳號池跨節點狀態儲存架構（維持 per-node independent `Pool` 設計）。

## Decisions

### Decision 1：三層防線落實台灣 16 張麻將談話用語

- **作法**：
  1. **來源淨化（Zero Non-TW Input Contamination）**：
     - 清理 `builtInPersonas` 範例句：`QKMJ0` 改「那巡」為「前幾輪／剛才那幾手」；`QKMJ6` 改「切得這麼果斷」為「打得這麼果斷」；`QKMJ7` 改「那巡」為「剛才這幾手」。
     - 清理 `moodPoolForTrigger` 與 `banterTriggerDescription`：`牌山` → `牌牆／海底`、`立直` → `報聽（聽牌）`、`流局` → `臭莊（流局）`、`尾盤關鍵張` → `海底尾聲`。
     - 精確化 `Bot` 事件摘要（`buildRulesBanterJob`、`buildHandEndedBanter`）：
       - `RiichiDeclaredEvent`：「自己宣告聽牌」／`"<角色>宣告聽牌了"`（完全移除「立直」）。
       - `MeldDeclaredEvent`：依 `e.Meld.Kind` 映射台灣用語 helper `meldActionLabel(kind rules.MeldKind)`（`MeldChow` → `吃牌`、`MeldPong` → `碰牌`、`MeldExposedKong` → `明槓`、`MeldAddedKong` → `加槓`、`MeldConcealedKong` → `暗槓`，預設 `吃碰槓`），取代「鳴牌」。
       - `HandEndedEvent`：和局改為「本局臭莊（流局）」；胡牌依 `e.Score.WinKind` 細分 `WinSelfDraw`（`自己自摸（%d 台）`／`%s自摸（%d 台）`）、`WinRobKong`（`自己搶槓胡牌（%d 台）`／`%s搶槓胡牌（%d 台）`）與一般放槍胡牌（`自己胡牌（%d 台）`／`自己放槍了（%d 台）`／`%s胡牌（%d 台）`）。
  2. **系統提示詞明確詞彙契約（Prompt Contract）**：
     - 於 `buildBanterSystemPrompt` 條款 1 明確規定「必須使用道地台灣 16 張麻將牌桌談話用語」，列舉慣用詞（聽牌／報聽、吃／碰／明槓／暗槓／加槓、胡牌、開胡、自摸、門清自摸、放槍、臭莊／流局、牌牆、海底、連莊、幾台、過水、跟張、打安全牌、打／拆／丟），並明文禁止使用日麻／中國大陸／港式麻將詞彙（立直、鳴牌、副露、放銃、出銃、榮和、點炮、放炮、牌山、牌河、巡目、振聽、役滿、滿貫、寶牌、點棒、幾番、食糊、截胡、和牌、糊牌）。
  3. **輸出端靜默術語守門（`SanitizeBanter` Defense-in-Depth）**：
     - 新增 `nonTaiwanMahjongExpr` 正則，比對無日常中文誤判風險的專用非台灣麻將術語：`立直|鳴牌|副露|放銃|出銃|榮和|點炮|放炮|牌山|牌河|巡目|振聽|役滿|滿貫|跳滿|倍滿|寶牌|點棒|食糊|食胡|截胡|流局滿貫|糊牌`（刻意排除「和牌」「自摸和」「幾番」「切」等會與「隨和牌友」「我和牌友」「自摸和連莊」「一番好意」「一切順利」撞字的子字串，改由系統提示詞引導）。
     - 若模型輸出命中 `nonTaiwanMahjongExpr`，與既有的 `unsafeBanterExpr` 一致採靜默丟棄（回傳 `""`），維持牌桌乾淨且絕不中斷對局。
- **考量過的替代方案**：
  - *僅改系統提示詞而不加輸出過濾*：LLM（即使給予明確指示）仍有小機率在看到「宣告」或連莊情境時冒出「立直」「放銃」「牌山」等高頻訓練語料詞彙；加上確定性正則守門可保證玩家絕對看不到這些詞。
  - *以字串替換自動改寫輸出（如把「點炮」取代成「放槍」）*：替換可能破壞原句文法（例如「立直一發」改寫後仍語意怪異，或對「番」「切」等單字造成日常中文誤傷如「一番功夫」「一切」）。採用「明確詞彙表引導 + 零誤判專用術語靜默丟棄」最穩健。

### Decision 2：`Pool.reserveAccount` 均勻隨機挑選空閒 AI 與可注入加密種子 RNG

- **作法**：
  - 在 `Pool` 結構新增欄位 `rng *rand.Rand`（由既有 `p.mu` 保護，不增加額外鎖）。
  - 新增建構選項 `WithPoolRNG(src rand.Source) PoolOption`：若 `src == nil` 回傳 `fmt.Errorf("pool rng source must not be nil: %w", ErrInvalidConfig)`，與 `WithBanterRNG` 錯誤風格一致。
  - 未提供 `WithPoolRNG` 時，預設呼叫 `defaultCryptoSeededPoolRNG()`：使用 `crypto/rand.Read` 讀取 32 bytes 建立 `rand.NewChaCha8(seed)`（若 `crypto/rand.Read` 極端異常則以 `time.Now().UnixNano()` 與黃金比例常數回退至 `rand.NewPCG`），確保同一毫秒內建立的複數 `Pool` 或節點重啟後皆不會產生相同順序。
  - 在 `Pool.reserveAccount(refreshed, excluded)`（已持有 `p.mu`）內：
    1. 同步 `refreshed` 餘額至 `p.accounts`。
    2. 篩選所有 `!p.inUse[lower] && !excluded[lower]` 的空閒帳號索引（或切片 `candidates`）。
    3. 若無任何候選，回傳 `(table.PlayerIdentity{}, "", false)`。
    4. 以 `chosen := candidates[p.rng.IntN(len(candidates))]` 均勻隨機選取 1 位，標記 `p.inUse[lower] = true` 並回傳。
- **考量過的替代方案**：
  - *建構 `Pool` 時洗牌 `p.accounts` 一次再線性掃描*：雖然初次開桌會隨機，但一旦某批 AI 被釋放回池，之後每次召喚仍會偏向抽到陣列前段的同一批帳號；每次 `reserveAccount` 對「當下所有空閒候選」做 `IntN(len(candidates))` 才能確保每次召喚皆為真正的均勻隨機挑選。
  - *直接呼叫套件級 `rand.IntN`（全域共享狀態）*：無法於測試中注入確定性 `rand.Source` 精準驗證隨機挑選與邊界條件，也與本專案 `WithBanterRNG` / `WithRNGFactory` 的顯式依賴注入風格不一致。

## Risks / Trade-offs

- **[Risk] 過嚴的輸出正則可能誤殺正常台灣口語** → **Mitigation**：`nonTaiwanMahjongExpr` 嚴格限定於日常台灣對話中絕不會自然出現的專用非台麻術語（排除單字與易撞字詞如「番」「切」「巡」「銃」「和牌」「自摸和」），對易撞字詞改由系統提示詞引導，並於 `banter_test.go` 加入台灣口語正向不誤殺測試案例（如「隨和牌友」「我和牌友」「自摸和連莊」「一番好意」「一切順利」「這把開胡」「臭莊了」「門清自摸三台」）。
- **[Risk] 既有測試中若有隱含假設 `AcquireBot` 一定先回傳 `QKMJ0` 可能間歇性失敗** → **Mitigation**：盤點 `internal/bot/pool_test.go`、`internal/table/*_test.go`、`internal/lobby/*_test.go`：`table` 與 `lobby` 測試皆使用自家 stub/fake `BotFactory`，`pool_test.go` 僅於僅剩 1 名空閒候選時斷言特定帳號名；新增隨機性測試時以 `WithPoolRNG` 注入固定種子確保 CI 100% 確定性不 flaky，同時輔以預設加密隨機來源的統計非單調性驗證。
- **[Risk] 改動 `banter.go` 範例與摘要可能導致既有單元測試字面斷言更新** → **Mitigation**：同步更新 `banter_test.go` 與 `bot_test.go` 中的預期字面（如「尾盤」改為「海底」、新增「宣告聽牌」／「吃牌／碰牌／明槓／暗槓／加槓」／「自摸」／「臭莊」斷言），確保測試與新規範完全對齊。
