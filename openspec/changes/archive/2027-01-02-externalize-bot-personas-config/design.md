# Design

## Context

詳見 [proposal.md](proposal.md)。目前 `internal/bot` 透過套件私有陣列 `builtInPersonas` 與 `PersonaFor(username)` 提供固定 10 位 AI 玩家（`QKMJ0`–`QKMJ9`）人設，`cmd/qkmj` 尚無外部設定入口。此外 `cmd/qkmj/arch_test.go` 強制 `internal/bot` 維持精簡核心層，因此 YAML 檔案 I/O 與解析應留於 `cmd/qkmj` Composition Root，而純資料模型、覆寫合併與安全驗證留於 `internal/bot`。

## Goals / Non-Goals

**Goals:**
- 讓站長在不修改程式碼的情況下，透過單一外部 YAML/JSON 設定檔（`--bot-personas-file` / `QKMJ_BOT_PERSONAS_FILE`）自訂 1–10 位 `QKMJ0`–`QKMJ9` 的人設與健談度。
- 啟動階段嚴格 fail-fast 驗證（不受 `GEMINI_API_KEY` 是否設定影響），執行期 Bot 入座（`AcquireBot`）熱重載且對壞檔具備 last-known-good 容錯。
- `internal/bot` 維持零外部 YAML 依賴；4 條核心安全／台灣麻將規則永遠由程式碼鎖死附加。
- 提供 `deploy/bot-personas.example.yaml` 並以測試防漂移，避免範例檔與內建人設脫節。

**Non-Goals:**
- 不開放修改 `QKMJ0`–`QKMJ9` 帳號名稱（避免牽動資料庫 seed、保留字前綴、破產補助與戰績查詢）。
- 不將人設寫入 SQLite／rqlite 資料庫，亦不新增跨節點同步協議或遊戲內編輯指令。
- 不支援覆寫系統核心 4 條安全規則或台灣麻將術語黑名單。

## Decisions

### 1. 分層職責切分（`internal/bot` vs `cmd/qkmj`）
- **`internal/bot`**（純 Go stdlib，無檔案系統 I/O、無 YAML 依賴）：
  - `DefaultPersonas() []Persona`：回傳內建 10 組人設深拷貝，供合併基準與測試／範例檔同步比對。
  - `PersonaOverride` 結構使用指標欄位（`Title *string`, `Background *string`, `Personality *string`, `SpeechStyle *string`, `Examples *[]string`, `Talkativeness *float64`）精確區分「未提供（沿用內建預設）」與「明確提供（覆寫，包含 `examples: []` 清空範例）」。
  - `PersonaCatalog`（不可變 map 封裝）與 `MergePersonaOverrides(overrides map[string]PersonaOverride) (*PersonaCatalog, error)`：
    - 大小寫不敏感驗證鍵名必屬內建 `QKMJ0`–`QKMJ9`，並偵測重複鍵名（如同時出現 `QKMJ0` 與 `qkmj0`）。
    - 單欄消毒：移除 ASCII/Unicode 控制字元、將換行與多餘空白摺疊為單空白；拒絕空白 `Title`、空白範例項目與非法 `Talkativeness`（非 finite 或超出 `[0.1, 2.0]`）。
    - 單欄長度上限（`Title <= 24`、`Background <= 80`、`Personality <= 80`、`SpeechStyle <= 80`、`Examples[i] <= 60` runes）＋組合後 `buildBanterSystemPrompt(merged)` 總字數不得超過 `MaxCustomBanterSystemPromptRunes = 480`（內建 10 組單元測試仍鎖死 `MaxBanterSystemPromptRunes = 380`）。
  - `PersonaResolver func(username string) Persona`、`WithPersona(Persona) Option`（供單獨建構 `Bot` 或 `Pool` 使用）與 `WithPersonaResolver(PersonaResolver) PoolOption`：
    - `Pool.AcquireBot` 在 `NewBot` 前於鎖外呼叫 `p.personaResolver(chosen.Username)`（若已設定），將解析出之 `Persona` 透過 `WithPersona(persona)` 傳入 `NewBot`（排在 `p.botOpts` 之後確保生效）。
- **`cmd/qkmj/personas.go`**（Composition Root，使用 `github.com/goccy/go-yaml`）：
  - `filePersonaProvider` 封裝檔案路徑、檔案修改資訊快取（`modTime` + `size`）與 `sync.RWMutex` 保護之最後一份有效 `*bot.PersonaCatalog`。
  - 使用 `yaml.NewDecoder(bytes.NewReader(raw), yaml.DisallowUnknownField(), yaml.Strict())` 解析頂層 `type personaFileDocument struct { Personas map[string]personaOverrideYAML \`yaml:"personas"\` }`（因為 JSON 為 YAML 子集，天然同時支援 `.yaml`/`.yml`/`.json`）。
  - 檔案大小以 `io.LimitReader(f, maxPersonasFileBytes+1)` 限制上限 `64 KiB`，超過即報錯防範記憶體耗盡。
  - 啟動時呼叫 `newFilePersonaProvider(path, logger)` 立即完成首次讀取、解碼、轉成 `map[string]bot.PersonaOverride` 並呼叫 `bot.MergePersonaOverrides`；任何錯誤皆直接回傳中止啟動（fail-fast）。
  - 執行期 `Resolve(username)` 先以 `os.Stat` 比對 `modTime` 與 `size`（避免無變更時重複讀檔與解析）；若有變更才重讀並以單一互斥重載路徑更新快取，失敗時記 `slog.Warn` 並沿用上一份有效 `*bot.PersonaCatalog`。
  - **為何選 `goccy/go-yaml` 而非新增其他 YAML 套件？** `github.com/goccy/go-yaml` 已隨 `gin` 存在於 `go.mod` 中，零額外套件體積膨脹，且原生支援 `DisallowUnknownField` 與嚴格重複 key 檢查。

### 2. 啟動驗證時機與 `--bot-personas-file` 旗標優先序
- `parseConfig` 新增 `botPersonasFile string`：`--bot-personas-file` 覆寫 `QKMJ_BOT_PERSONAS_FILE`，兩者皆未設時為 `""`（不載入外部檔）。
- 在 `initRuntime`（啟動資料庫之後、啟動 Lobby 之前），只要 `cfg.botPersonasFile != ""` 就立刻呼叫 `newFilePersonaProvider(cfg.botPersonasFile, logger)` 驗證，即使 `GEMINI_API_KEY` 未設或 `maxBots == 0` 亦先 fail-fast，避免錯誤組態潛伏到開啟 AI 時才爆發。
- 通過後將 `bot.WithPersonaResolver(provider.Resolve)` 注入 `buildBotFactory`（`NewGooglePool`）與 `buildLocalBotFactory`（`--local-tui`）。

### 3. 範例檔防漂移機制
- 新增 `deploy/bot-personas.example.yaml`，以 `#` 註解說明支援格式、欄位限制、`480` 字元總長護欄與熱重載行為，並完整列出 `QKMJ0`–`QKMJ9` 內建人設。
- 於 `cmd/qkmj/personas_test.go` 新增測試直接載入 `../../deploy/bot-personas.example.yaml`，驗證嚴格解碼零錯誤且 10 位角色與 `bot.DefaultPersonas()` 逐欄相等。

## Risks / Trade-offs

- **[檔案 `mtime` 秒級解析度導致極短時間內連續兩次覆寫同一長度內容可能命中快取]** → 同時檢查 `modTime`、`size` 與於 `reload` 支援 `os.SameFile`/inode 或於測試中修改檔案長度／推進 mtime；實務上站長編輯人設檔幾乎不會在同一納秒維持相同位元組長度。更穩妥作法是當檔案存在時直接檢查 `(modTime, size)`，若 `modTime` 或 `size` 任一改變即重讀，成本極低且已足夠涵蓋實務熱更新。
- **[`goccy/go-yaml` `Strict()` 與重複 key／大小寫 key 交互行為]** → 除了交由 `goccy/go-yaml` 抓完全相同 key 與未知欄位，仍在 `internal/bot.MergePersonaOverrides` 進行大小寫正規化後重複檢查（擋住同時寫 `QKMJ0` 與 `qkmj0`），雙重保險。
- **[站長誤寫入 prompt injection 語句到範例或背景]** → `buildBanterSystemPrompt` 永遠固定附加 4 條核心規則與 `<player_chat_data>` 資料邊界聲明，且人設檔本身屬於受信任之站長維運設定檔（與 `motd.txt` 同等級），仍過濾控制字元與換行以保持提示詞結構乾淨。
