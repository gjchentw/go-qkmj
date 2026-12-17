# Design: AI 玩家類人類出牌節奏與說完話再出牌對齊

## Context

`internal/bot/bot.go` 目前的事件迴圈結構如下：
1. `eventLoop` 收到 `table.Event` 後先呼叫 `b.handleEvent(tracker, ev)`；若該事件觸發牌桌幹話，透過 `b.enqueueBanter(job)` 丟進 buffered channel `b.banterCh`（容量 1），交由獨立 goroutine `banterLoop` 呼叫 `BanterGenerator.GenerateBanter` 與 `ChatSubmitter.SendChat`。
2. `eventLoop` 緊接著呼叫 `b.processPendingAction(ctx, tracker, submitter)`，呼叫 `b.nextAction(ctx, tracker)`（同步走快速路徑或 Decisions API）後立刻執行 `submitter.SubmitAction`。

由於沒有思考冷卻與發言完成對齊，AI 出牌與聊天完全脫節，且三家 AI 連續出牌過快。`internal/table` 並無硬性回合踢人計時器（僅外部結算 I/O 有 `DefaultSettleTimeout = 5s`），因此於 `internal/bot` 內實作受上限約束的類人類節奏與發言同步完全安全，不需更動 `internal/rules` 或 `internal/table`。

## Goals / Non-Goals

- **Goals**：
  - 提供自然、約真人 3/4 速度之分級思考冷卻，並扣除決策計算耗時以維持一致體感。
  - 讓 Decision API 與 Banter LLM **平行執行**（節省總延遲），在送出非摸牌動作前等待自身進行中之發言工作（上限 4 秒），發言成功後補 0.4 秒自然停頓。
  - 確保 100% `-race` 潔淨、零 goroutine 洩漏、零卡桌死鎖。
  - 提供 `WithThinkScale(0)` 讓既有高速單元與 E2E 測試維持毫秒級完成。
  - 透過 `--bot-think-scale` / `QKMJ_BOT_THINK_SCALE` 讓維運與開發者可彈性調整節奏。
- **Non-Goals**：
  - 不等待「其他座位 AI」的發言（僅等待自己進行中的發言，避免跨座連鎖延遲）。
  - 不在 `ActionDraw`（摸牌）前等待發言（摸牌屬於流暢過場，僅套用 `0.4s–0.8s` 短延遲）。
  - 不修改 `internal/table` 或 `internal/rules` 的事件契約。

## Decisions

### 1. 常數與動作分級思考區間

於 `internal/bot/bot.go` 定義匯出常數與設定欄位：
- `DefaultThinkScale = 1.0`、`MaxThinkScale = 3.0`
- `DefaultBanterWaitTimeout = 4 * time.Second`
- `DefaultPostBanterBeat = 400 * time.Millisecond`
- `WithThinkScale(scale float64) Option`：拒絕 `math.IsNaN(scale) || math.IsInf(scale, 0) || scale < 0 || scale > MaxThinkScale`，回傳 `ErrInvalidConfig`。
- `WithBanterWaitTimeout(d time.Duration) Option`：拒絕 `d < 0`，回傳 `ErrInvalidConfig`（`0` 代表停用出牌前等待發言）。

各 `rules.PlayerAction` 基準冷卻區間（乘上 `thinkScale`）：
| 動作類型 | 基準區間 |
|---|---|
| `rules.ActionDraw` | `400ms – 800ms` |
| `rules.ActionDiscard` | `1200ms – 2600ms` |
| `rules.ActionClaim`（`ClaimWin`）／`rules.ActionSelfDeclare`（`SelfDeclareSelfWin`） | `600ms – 1000ms` |
| `rules.ActionClaim`（非胡，含選吃）／`rules.ActionSelfDeclare`（非自摸） | `800ms – 1600ms` |
| `rules.ActionReady` | `1200ms`（固定或 `1100ms–1300ms`，規格定為 `1.2s`） |

於區間 `[minD, maxD]` 內使用 `minD + time.Duration(rng.Int64N(int64(maxD-minD+1)))` 均勻隨機取樣，再以 `time.Duration(float64(base) * scale)` 縮放。

### 2. 平行決策與無競態之「說完話再出牌」同步機制

為避免 Decision API 與 Banter LLM 串行疊加延遲，並確保 `-race` 潔淨且覆寫佇列不造成死鎖，設計如下：

1. **獨立的 RNG 實例**：
   - 目前 `b.rng` 在 `banterLoop` 內以 `rand.New(b.rng)` 使用；`eventLoop` 計算思考冷卻時絕不可共用同一個無鎖 `rand.Source`。
   - 於 `NewBot` 建構期由輸入 `cfg.rng` 衍生兩組獨立的 `rand.Source`（`eventLoop` 用 `b.thinkRNG *rand.Rand`，`banterLoop` 用 `b.banterRNG *rand.Rand`），各自僅由單一 goroutine 持有，零鎖零競態且仍保持完全確定性。
2. **每筆 `banterJob` 綁定狀態追蹤器（`banterTracker`）**：
   - 在 `Bot` 上新增受 `banterMu sync.Mutex` 保護的輕量追蹤欄位：
     - `activeBanterDone chan struct{}`（代表「最新一筆尚未結束之發言工作」的完成通知 channel；每筆工作結束或被覆寫丟棄時必透過 `sync.Once` 關閉）。
     - `activeBanterSent *atomic.Bool`（該筆工作是否實際呼叫 `SendChat` 成功送出訊息）。
   - `enqueueBanter(job)`：
     - 為 `job` 建立 `done := make(chan struct{})` 與 `sent := &atomic.Bool{}`。
     - 先記錄為 `b.activeBanterDone = done`、`b.activeBanterSent = sent`。
     - 嘗試寫入 `b.banterCh`（容量 1）；若佇列滿而先 drain 掉舊工作，MUST 立即關閉舊工作的 `done` channel（防止任何等待者懸掛），再推入新工作；若推入失敗（極端競態），則關閉新工作的 `done`。
   - `processBanterJob`：
     - 以 `defer job.finish()` 確保不論正常送出、被機率／冷卻過濾、遇 429／錯誤或 `ctx` 取消，都會關閉 `job.done`。
     - 僅於 `chatSubmitter.SendChat` 成功送出非空對話後設 `job.sent.Store(true)`。
     - 當 `banterLoop` 退出時（`ctx.Done()`），排空 `b.banterCh` 殘留工作並呼叫 `finish()`。
3. **`processPendingAction` 執行順序**：
   ```
   turnStart := time.Now()
   action, consumed, ok := b.nextAction(ctx, tracker) // 與 banterLoop 平行執行！
   if !ok { return }

   targetDelay := b.computeThinkDelay(action) // thinkScale == 0 時回傳 0
   if b.thinkScale > 0 {
       if shouldWaitForBanter(action) && b.banterWaitTimeout > 0 {
           sent, waitOK := b.waitForActiveBanter(ctx, b.banterWaitTimeout)
           if !waitOK { return } // ctx 已取消
           if sent {
               beat := time.Duration(float64(DefaultPostBanterBeat) * b.thinkScale)
               if !sleepContext(ctx, beat) { return }
           }
       }
       remaining := targetDelay - time.Since(turnStart)
       if remaining > 0 {
           if !sleepContext(ctx, remaining) { return }
       }
   }
   // 提交 submitter.SubmitAction(...)
   ```
   - 若 `waitForActiveBanter` 在 1.0 秒內等到發言送出，再補 `0.4s` 自然停頓（共 1.4s），若該次棄牌目標思考冷卻為 2.0s，最後只需再等 `0.6s`；若目標思考冷卻為 1.2s，則 `remaining <= 0` 不再額外等待（等待發言耗時已自然折抵）。
   - 若發言超過 `4s` 仍未完成，`waitForActiveBanter` 逾時回傳 `(false, true)`，且 `remaining <= 0`，立即提交動作，絕不卡桌。
   - 若 `banterLoop` 未啟動（無 `BanterGenerator` 或 `WithChatModel("")`），`activeBanterDone` 為 `nil`，`waitForActiveBanter` 零開銷直接返回。

### 3. `cmd/qkmj` 組態與既有測試相容性

- `cmd/qkmj/main.go`：
  - 新增 `parseFloatRangeEnv(name, raw string, fallback, minVal, maxVal float64) (float64, error)`（拒絕 `NaN`/`Inf` 與超出區間值）。
  - `appConfig` 新增 `botThinkScale float64`，預設 `bot.DefaultThinkScale`（`1.0`），對應 `QKMJ_BOT_THINK_SCALE` 與 `--bot-think-scale`。
  - 於 `buildBotFactory` 與 `buildLocalBotFactory` 透過 `bot.WithPoolBotOptions(bot.WithThinkScale(cfg.botThinkScale))` 注入。
  - 於 `initAI` 啟動日誌記錄 `"think_scale", cfg.botThinkScale`。
- **既有高速測試保護**：
  - `internal/bot`、`internal/tui`、`cmd/qkmj` 等既有測試中建構 `Bot`／`Pool` 執行多回合對局的案例，需補上 `bot.WithThinkScale(0)`（或 `--bot-think-scale=0`），確保完整 `go test -race ./...` 維持秒級快速回報；另撰寫專門測試驗證 `DefaultThinkScale`、各動作冷卻折抵與「說完話再出牌」同步行為。

## Risks / Trade-offs

- **風險 1：測試因真實時間等待變慢或不穩定（flaky）**
  - *緩解*：既有對局測試統一傳入 `WithThinkScale(0)`；新增的節奏／同步測試使用小倍率（如 `WithThinkScale(0.05)`）或明確較短 `WithBanterWaitTimeout(80*time.Millisecond)`搭配 channel 同步驗證先後順序，不依賴緊繃的毫秒誤差。
- **風險 2：`enqueueBanter` 與 `processPendingAction` 同時操作造成漏等或死鎖**
  - *緩解*：`eventLoop` 為單一 goroutine，依序呼叫 `handleEvent`（內含 `enqueueBanter`）後才呼叫 `processPendingAction`，因此同事件觸發的 `banterJob` 必已在呼叫 `waitForActiveBanter` 前註冊完成；且所有 `banterJob` 路徑皆有 `defer job.finish()` 關閉 `done`，加上 `time.NewTimer(timeout)` 與 `ctx.Done()` 雙重退出，完全杜絕死鎖。
