# Proposal: AI 玩家類人類出牌節奏與說完話再出牌對齊（`ai-human-pacing-and-chat-sync`）

## Why

目前 `internal/bot` 收到輪到動作事件後，透過 `decideWithFallback` 取得合法動作便於零延遲下立即呼叫 `SubmitAction`，且與 `banterLoop` 完全獨立非同步運作，導致實戰對局出現三個明顯體感與成本問題：

1. **說話與出牌時間軸錯位**：`gemini-3.8-flash` 聊天生成約需 0.8–2.5 秒，這段期間 3 家 AI 已瞬間推進 3–5 巡，使得 AI 的牌桌幹話常在事過境遷後才出現，破壞情境代入感。
2. **與 3 家 AI 對局節奏過快且疲勞**：真人玩家幾乎毫無喘息空間，剛打出牌就瞬間回到自己回合，缺乏真實麻將牌桌的觀察與思考節奏。
3. **短時間內 AI API 呼叫密度過高**：過度緊湊的回合推進拉高單位時間內的 Decisions API 與聊天 API 呼叫頻率，直接增加短期 API 花費。

## What Changes

1. **類人類分級思考冷卻（約真人 3/4 速度，且折抵 Decision API 耗時）**：
   - 於 `internal/bot` 為 AI 各類動作建立分級思考區間（以 `DefaultThinkScale = 1.0` 為基準，於區間內均勻隨機取樣並乘上 `thinkScale`）：
     - `ActionDraw`（摸牌）：`0.4s – 0.8s`
     - `ActionDiscard`（打牌）：`1.2s – 2.6s`
     - `ActionClaim`（吃／碰／明槓／選吃／過）、`ActionSelfDeclare`（非自摸：暗槓／加槓／補花／立直／過）：`0.8s – 1.6s`
     - `ClaimWin`／`SelfDeclareSelfWin`（胡牌／自摸）：`0.6s – 1.0s`
     - `ActionReady`（局間準備）：`1.2s`
   - 實際等待時間 MUST 扣除本次 `nextAction`（包含 Decision API 往返）已耗用之時間，維持穩定且自然的體感節奏，避免雙重延遲。
2. **「說完話再出牌」之有界同步對齊（防卡桌上限 4 秒）**：
   - 輪到 AI 送出 `ActionDiscard`、`ActionClaim`（含選吃）、`ActionSelfDeclare` 或 `ActionReady` 時，若**自己**目前有進行中或已排入佇列的牌桌聊天工作（`banterLoop`），AI SHALL 等待自己的發言工作結束（預設上限 `DefaultBanterWaitTimeout = 4s`），再提交動作；`ActionDraw` 維持輕快節奏不需等待。
   - 若發言工作於上限內成功送出聊天訊息，額外保留短暫自然停頓（`DefaultPostBanterBeat = 400ms * thinkScale`）再送出動作，讓對話清晰落在出牌前。
   - 等待發言所耗時間直接計入本次思考冷卻（折抵不疊加）；若發言逾時、失敗、遇 `429` 或 `ctx` 取消，立即放行送出動作，絕不卡桌。
3. **可設定與快速測試支援**：
   - 新增 `bot.Option`：`WithThinkScale(scale float64)`（預設 `1.0`，合法區間 `[0, 3.0]`；設為 `0` 時停用所有思考延遲與發言後停頓，供自動化測試高速執行）與 `WithBanterWaitTimeout(d time.Duration)`（預設 `4s`，`0` 停用出牌前等待發言，負值回傳 `ErrInvalidConfig`）。
   - 於 `cmd/qkmj` 新增 `--bot-think-scale` 旗標與 `QKMJ_BOT_THINK_SCALE` 環境變數（預設 `1.0`，範圍 `0..3.0`，啟動期驗證），同步接入伺服器 `NewGooglePool` 與 `--local-tui` 離線 AI 池，並更新 `docs/deployment.md`。

## Capabilities

### New Capabilities

（無新增獨立 capability；既有 `bot/ai-player` 與 `adapter/node-runtime` 能力直接擴充。）

### Modified Capabilities

- `bot/ai-player`：更新 `單一金鑰非同步牌桌幹話聊天` 以允許有界上限之出牌前等待發言，並新增 `類人類分級思考冷卻與耗時折抵`、`說完話再出牌之有界同步對齊` 兩項規格。
- `adapter/node-runtime`：新增 `AI 思考節奏倍率組態（--bot-think-scale / QKMJ_BOT_THINK_SCALE）` 規格。

## Impact

- **修改檔案**：
  - `internal/bot/bot.go`（思考冷卻計算、平行決策＋發言有界等待、`WithThinkScale`、`WithBanterWaitTimeout`、獨立 RNG 防競態）
  - `internal/bot/*_test.go`、既有用到 `bot.NewPool` / `bot.NewBot` 的高速單元與 E2E 測試（必要處注入 `WithThinkScale(0)` 避免拖慢測試套件）
  - `cmd/qkmj/main.go`、`cmd/qkmj/main_test.go`（`--bot-think-scale` / `QKMJ_BOT_THINK_SCALE` 解析驗證與接線）
  - `docs/deployment.md`（補充 `QKMJ_BOT_THINK_SCALE` / `--bot-think-scale` 說明）
- **架構與相容性**：完全維持 `internal/bot` 純 Go 分層邊界，不更動 `internal/rules` 與 `internal/table`（`internal/table` 無硬性回合踢人逾時，4 秒有界等待安全無虞），零外部相依新增。
