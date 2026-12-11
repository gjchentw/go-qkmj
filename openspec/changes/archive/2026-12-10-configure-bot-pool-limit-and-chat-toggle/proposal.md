# Proposal

## Why

目前部署節點只要設定 `GEMINI_API_KEY`，便固定開放全部 10 位 AI 機器人（`QKMJ0`–`QKMJ9`）同時被召喚入桌，且 `QKMJ_GEMINI_CHAT_MODEL` 若設為空字串會被自動回填為預設模型 `gemini-3.8-flash`，導致運維無法依預算彈性限縮同時在線的 AI 數量，也無法單獨關閉 AI 聊天 LLM 呼叫以節省 API 費用。

本變更提供兩項面向成本控管的執行期組態能力：允許設定全節點同時可召喚 AI 玩家上限（預設 `10`，可調降為 `0..10`），並支援將 `QKMJ_GEMINI_CHAT_MODEL`（或 `--gemini-chat-model`）明確設為空字串時完全停用 AI 玩家發言聊天功能，使 AI 僅專心進行打牌決策。

## What Changes

- **全節點可召喚 AI 玩家上限組態（`QKMJ_MAX_BOTS` / `--max-bots`）**：
  - 於 `cmd/qkmj` 新增環境變數 `QKMJ_MAX_BOTS` 與對應旗標 `--max-bots`（旗標優先於環境變數，預設 `10`，有效範圍 `0..10`；非整數、負數或大於 `10` 於啟動期立即回傳設定錯誤）。
  - 當值為 `1..10` 時，`bot.Pool` 新增建構選項 `WithMaxActiveBots(limit)` 限制全節點同時佔用（`inUse`）的 AI 上限，但仍保留全部 `QKMJ0`–`QKMJ9` 10 位角色進行均勻隨機挑選；同時佔用數達上限時再呼叫 `/ai` 即回傳無可用 AI（`ErrNoAvailableBot`），待任一 AI 離桌歸還後即可重新隨機召喚。`--local-tui` 本機試玩池亦套用相同上限。
  - 當值為 `0` 時，直接停用 AI 召喚（不建立 `GoogleClient` 或 `Pool`，`/healthz` 回報 `"ai": "disabled"`，`/ai` 回報未配置 AI 功能）。
- **明確設定聊天 LLM 模型為空字串時關閉 AI 發言聊天（`QKMJ_GEMINI_CHAT_MODEL` / `--gemini-chat-model`）**：
  - `cmd/qkmj` 改用 `os.LookupEnv` 語意區分「未設定」與「明確設為空字串（含純空白）」：
    - 未設定 `QKMJ_GEMINI_CHAT_MODEL` 且未傳 `--gemini-chat-model`：沿用預設 `gemini-3.8-flash`（開啟 AI 聊天）。
    - 明確設定 `QKMJ_GEMINI_CHAT_MODEL=""`（或純空白）或傳入 `--gemini-chat-model=""`：關閉 AI 聊天功能（若同時傳入非空旗標，旗標仍優先覆蓋環境變數）。
  - `internal/bot` 允許 `WithChatModel("")`（含純空白）代表關閉聊天功能：`GoogleClient.ChatEnabled()` 回傳 `false`、`ChatModel()` 回傳 `""`、`GenerateBanter` 立即短路回傳 `"", nil` 不發送任何 HTTP 請求；`NewGooglePool` 在 `!client.ChatEnabled()` 時不掛載 `BanterGenerator`，使 `Bot.Start` 完全不啟動 `banterLoop` 背景 goroutine，AI 仍正常透過決策模型打牌。
  - 啟動結構化日誌明確呈現 `max_bots`、`chat_enabled` 與 `chat_model`，便於運維核對生效設定（絕不輸出 `GEMINI_API_KEY`）。

## Capabilities

### New Capabilities

（無新增能力；屬既有 AI 玩家執行期與節點組態能力之擴充與修正。）

### Modified Capabilities

- `bot/ai-player`: 新增可配置同時在席 AI 上限（`WithMaxActiveBots` 與 `QKMJ_MAX_BOTS`／`--max-bots`，預設 `10`、範圍 `0..10`），並新增當聊天模型明確設為空字串（`QKMJ_GEMINI_CHAT_MODEL=""`／`--gemini-chat-model=""`／`WithChatModel("")`）時關閉 AI 牌桌聊天與 `banterLoop` 之契約。

## Impact

- **受影響程式碼**：
  - `internal/bot/pool.go`、`internal/bot/pool_test.go`（`DefaultMaxBots`、`WithMaxActiveBots`、`MaxActive()`、`NewGooglePool` 依 `client.ChatEnabled()` 條件掛載 `BanterGenerator`）。
  - `internal/bot/google.go`、`internal/bot/google_test.go`（`WithChatModel("")` 停用聊天、`ChatEnabled()`、`GenerateBanter` 空模型短路）。
  - `cmd/qkmj/main.go`、`cmd/qkmj/main_test.go`、`cmd/qkmj/gateways_test.go`、`cmd/qkmj/adapter_test.go`、`cmd/qkmj/local_tui_test.go`（改用 `LookupEnv` 語意、`QKMJ_MAX_BOTS`／`--max-bots` 解析驗證、停用聊天與 `maxBots == 0` 處理與啟動日誌）。
- **不受影響層級**：`internal/rules`、`internal/table`、`internal/lobby`、`internal/store`、`internal/tui`、`internal/adapter/*` 皆無需任何改動。
- **向下相容性**：未設定 `QKMJ_MAX_BOTS` 與未設定 `QKMJ_GEMINI_CHAT_MODEL` 時，行為與既有版本完全一致（上限 `10` 位 AI、預設 `gemini-3.8-flash` 開啟聊天）。唯一程式介面調整為 `bot.WithChatModel("")` 由原先回傳 `ErrInvalidConfig` 改為明確關閉聊天功能。
