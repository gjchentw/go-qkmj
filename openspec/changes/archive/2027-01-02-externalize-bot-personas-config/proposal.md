# Proposal

## Why

目前 `go-qkmj` 內建 10 位 AI 玩家（`QKMJ0`–`QKMJ9`）的 persona 皆寫死在 `internal/bot/banter.go`，站長（admin）在不修改原始碼並重新編譯的前提下，無法自訂各 AI 角色的稱號、背景、個性、說話風格、口語範例或健談度。透過外部 YAML（並原生相容 JSON）覆寫設定檔與熱重載機制，站長即可像管理 `motd.txt` 一樣，直接透過掛載檔案打造符合自家站點風格的 10 位牌友。

## What Changes

- 於 `internal/bot` 新增 persona 注入與覆寫驗證能力：
  - 新增 `WithPersona(Persona)`、`WithPersonaResolver(PersonaResolver)`（或 `PoolOption`）與 `DefaultPersonas()` 查詢函式，讓 `Bot` 與 `Pool.AcquireBot` 不再寫死呼叫靜態 `PersonaFor`。
  - 新增 `PersonaOverride`（支援部分覆寫單一或多個 `QKMJ0`–`QKMJ9` 角色與個別欄位）與嚴格合併／消毒／驗證邏輯：拒絕未知帳號名、過濾控制字元與換行、檢查欄位字數與 `Talkativeness` 合法區間（`[0.1, 2.0]`），並驗證組合後之 `SystemInstruction` 不超過自訂上限（`MaxCustomBanterSystemPromptRunes = 480` 字元，內建 10 組仍維持既有 `MaxBanterSystemPromptRunes = 380` 字元護欄）；4 條核心安全與台灣麻將規則永遠由程式鎖死附加。
- 於 `cmd/qkmj` 新增外部設定檔旗標與熱重載提供者：
  - 新增 `--bot-personas-file` 旗標與 `QKMJ_BOT_PERSONAS_FILE` 環境變數（旗標優先於環境變數，預設空字串不啟用）。
  - 採用 YAML 為主格式（使用已在 `go.mod` 中之 `github.com/goccy/go-yaml` 升級為直接依賴，並原生相容 JSON），頂層結構為 `personas:` map（key 大小寫不敏感對應 `QKMJ0`–`QKMJ9`），開啟嚴格未知欄位檢查（`DisallowUnknownField`）與檔案大小上限（例如 `64 KiB`）。
  - 啟動時（只要有設定 `--bot-personas-file`，無論是否已設定 `GEMINI_API_KEY`）一律立即載入與嚴格驗證（fail-fast，路徑不存在、語法錯誤、未知欄位或超限直接回報錯誤中止啟動）。
  - 執行期每次 `Pool.AcquireBot` 呼叫 resolver 時檢查檔案 `mtime`/內容熱重載；若事後修改壞檔，記錄 warning 日誌並沿用上一份已驗證有效設定，絕不中斷線上牌局。
- 提供站長範本與部署文件：
  - 新增 `deploy/bot-personas.example.yaml` 完整列出內建 10 組人設與欄位註解，並以單元測試確保該範例檔與程式內建 10 組 `builtInPersonas` 同步且可通過嚴格解析。
  - 更新 `.env.example`、`compose.yaml`（以註解說明掛載方式，不影響預設單節點啟動）與 `docs/deployment.md`。

## Capabilities

### New Capabilities
- （無新增獨立 capability；本變更擴充既有 AI 玩家與節點組態能力）

### Modified Capabilities
- `bot/ai-player`: 支援可注入之 `PersonaResolver`、部分覆寫合併與嚴格安全驗證（含自訂人設 `480` 字元系統提示詞上限，4 條核心規則不可覆寫），並於 `Pool.AcquireBot` 動態解析人設。
- `adapter/node-runtime`: 新增 `--bot-personas-file`／`QKMJ_BOT_PERSONAS_FILE`（預設空字串）之 YAML/JSON 外部人設檔載入器，啟動時 fail-fast 驗證、執行期 Bot 入座熱重載（壞檔保留上次有效版本），附 `deploy/bot-personas.example.yaml` 範本與部署文件更新。

## Impact

- 影響程式碼：`internal/bot/types.go`、`internal/bot/banter.go`、`internal/bot/bot.go`、`internal/bot/pool.go`、`cmd/qkmj/main.go`（及新增 `cmd/qkmj/personas.go` 與對應單元測試）。
- 依賴變更：`go.mod` 將已存在於依賴樹（indirect）的 `github.com/goccy/go-yaml` 升為 direct 依賴；`internal/bot` 本身維持純 stdlib + `internal/rules` + `internal/table`（不引入 YAML 套件，維持核心層零外部框架污染）。
- 部署與文件：`deploy/bot-personas.example.yaml`、`.env.example`、`compose.yaml`、`docs/deployment.md`。
- 向後相容：預設 `--bot-personas-file=""` 完全維持現有行為，零破壞性變更。
