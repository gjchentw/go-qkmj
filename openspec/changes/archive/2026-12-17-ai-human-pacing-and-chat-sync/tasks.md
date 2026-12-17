# Tasks: AI 玩家類人類出牌節奏與說完話再出牌對齊（`ai-human-pacing-and-chat-sync`）

所有實作任務 MUST 嚴格遵守 `test-driven-development`（RED → GREEN → REFACTOR），且每次驗證執行 `go test -race ./...`。

## 1. `internal/bot`：思考冷卻與「說完話再出牌」同步（TDD）

- [x] 1.1 **RED**：於 `internal/bot/bot_pacing_test.go` 撰寫失敗測試，涵蓋：
  - `WithThinkScale`（預設 `1.0`、合法 `[0, 3.0]`、`0` 零延遲、拒絕負數／`>3.0`／`NaN`／`Inf` 回傳 `ErrInvalidConfig`）與 `WithBanterWaitTimeout`（預設 `4s`、`0` 停用等待、拒絕負數）。
  - 分級思考冷卻區間（摸牌、打牌、吃碰槓、胡／自摸、局間準備）與扣除 Decision API 耗時（不雙重疊加）。
  - 「說完話再出牌」順序保證（`SendChat` 嚴格先於 `SubmitAction`，且間隔 `>= DefaultPostBanterBeat * thinkScale`，等待時間折抵思考冷卻）。
  - 防卡桌保底：聊天端點延遲超過 `banterWaitTimeout`、回傳錯誤／`429`、佇列被新事件覆寫、或 `ctx` 取消時皆不卡桌且零 goroutine 洩漏。
  - `ActionDraw` 不等待進行中聊天；`WithChatModel("")`（無 `banterLoop`）零開銷略過等待。
- [x] 1.2 **GREEN**：於 `internal/bot/bot.go` 實作：
  - 匯出常數 `DefaultThinkScale`、`MaxThinkScale`、`DefaultBanterWaitTimeout`、`DefaultPostBanterBeat` 與選項 `WithThinkScale`、`WithBanterWaitTimeout`。
  - 分離 `thinkRNG` 與 `banterRNG`（各自單一 goroutine 持有，零競態）。
  - 實作 `computeThinkDelay(action)`、`shouldWaitForBanter(action)`、`banterJob` 完成通道追蹤（含佇列覆寫時立即關閉舊 `done` 與 `banterLoop` 退出排空）、`waitForActiveBanter` 與 `sleepContext`，並整合至 `processPendingAction`。
- [x] 1.3 **更新既有高速測試**：檢視 `internal/bot/*_test.go`、`internal/tui/e2e_test.go` 及相關整合測試，於需要高速完成多回合對局的測試案例傳入 `bot.WithThinkScale(0)`，執行 `go test -race ./...` 確認全數綠燈且無明顯變慢。

## 2. `cmd/qkmj` 組態、接線與部署文件（TDD）

- [x] 2.1 **RED**：於 `cmd/qkmj/main_test.go` 撰寫失敗測試，驗證：
  - `QKMJ_BOT_THINK_SCALE` 與 `--bot-think-scale` 預設 `1.0`、環境變數、旗標優先覆寫、設為 `0` 有效、以及無效值（`-0.1`、`3.1`、`NaN`、`Inf`、`abc`）於 `parseConfig` 立即回傳錯誤。
  - 伺服器 `buildBotFactory` 與 `--local-tui` 離線池皆正確套用 `botThinkScale`。
- [x] 2.2 **GREEN**：於 `cmd/qkmj/main.go` 新增 `parseFloatRangeEnv`、`appConfig.botThinkScale`、`--bot-think-scale`／`QKMJ_BOT_THINK_SCALE`，接入 `buildBotFactory`、`buildLocalBotFactory` 與 `initAI` 啟動日誌。
- [x] 2.3 **文件更新**：於 `docs/deployment.md` 環境變數／旗標對照表補充 `QKMJ_BOT_THINK_SCALE`／`--bot-think-scale` 說明與預設值。

## 3. 重構與封存前品質閘門（Pre-Archive Gate）

- [x] 3.1 執行 `make check`（`fmt-check`、`vet`、`lint`、`test-coverage`）與 `GOWORK=off make check`，確認總覆蓋率達標且零 lint 警告、零 race、零 goroutine 洩漏。
- [x] 3.2 針對完整 `git diff` 執行 `code-review-and-quality` 五軸審查（Correctness、Readability、Architecture、Security、Performance），解決所有 Critical / High 項目。
