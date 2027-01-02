# Spec Delta

## ADDED Requirements

### Requirement: 外部 AI 人設 YAML/JSON 設定檔與熱重載（--bot-personas-file / QKMJ_BOT_PERSONAS_FILE）
`cmd/qkmj` SHALL 提供 `--bot-personas-file` 旗標與 `QKMJ_BOT_PERSONAS_FILE` 環境變數（旗標優先於環境變數，預設空字串不啟用外部覆寫）。只要指定非空路徑，無論是否已設定 `GEMINI_API_KEY`，啟動階段 MUST 立即讀取（上限 `64 KiB`）、以嚴格 YAML/JSON 解析頂層 `personas:` map（拒絕未知欄位與未知角色名）並通過 `internal/bot` 安全驗證（fail-fast）；執行期每次 `Pool.AcquireBot` SHALL 檢查檔案變更並熱重載，若事後改壞或檔案暫不可讀則記 warning 日誌並沿用上一份有效設定。

#### Scenario: 啟動階段嚴格驗證並於無 GEMINI_API_KEY 時仍 fail-fast
- **WHEN** 以 `--bot-personas-file` 指向不存在檔案、含未知欄位（如 `speechStyle`）、未知角色（`QKMJ10`）或超過 480 字元上限之 YAML 檔啟動，即使未設定 `GEMINI_API_KEY`
- **THEN** 啟動階段立即回傳明確錯誤中止，不會靜默忽略設定錯誤

#### Scenario: 執行期熱重載更新人設且壞檔不中斷服務
- **WHEN** 節點以合法 YAML 人設檔啟動後，先將 `QKMJ0` 稱號更新為合法新值並觸發 `AcquireBot`，再刻意將檔案改壞為非法 YAML 後再次觸發 `AcquireBot`
- **THEN** 第一次 `AcquireBot` 即時套用最新稱號；第二次改壞後記錄 warning 日誌並安全沿用前一份有效設定，不回傳錯誤也不影響對局

#### Scenario: 支援標準 JSON 格式與部分欄位覆寫
- **WHEN** 站長透過 `QKMJ_BOT_PERSONAS_FILE` 指定合法 JSON 格式之部分覆寫檔（僅覆寫 `QKMJ3` 的 `title` 與 `talkativeness`）
- **THEN** 解析器成功載入並僅覆寫 `QKMJ3` 對應欄位，其餘欄位與角色保留內建預設

### Requirement: 內建 10 組人設範例檔、維運與創作文件同步
儲存庫 SHALL 提供 `deploy/bot-personas.example.yaml` 完整範例檔（含繁體中文欄位說明註解與完整 `QKMJ0`–`QKMJ9` 內建人設），並以自動化單元測試驗證該檔案可通過嚴格載入器解析且內容與 `bot.DefaultPersonas()` 完全一致。儲存庫 SHALL 提供正體中文專章 `docs/bot-personas.md`（涵蓋 Docker 目錄掛載熱重載、`docker logs` 驗收與排錯對照表、480 字元預算拆解、`SanitizeBanter` 避雷詞彙、`talkativeness` 體感配比、主題覆寫範例與外部 LLM 輔助生成 Prompt），並於 `.env.example`、`compose.yaml`、`docs/deployment.md`、`README.md` 與 `README.en.md` 同步連結與說明。

#### Scenario: 範例檔與程式內建 10 組人設保持完全同步
- **WHEN** 執行 `cmd/qkmj` 單元測試載入 `deploy/bot-personas.example.yaml`
- **THEN** 檔案通過嚴格解析與驗證，且解析出之 10 組 `Persona` 與 `bot.DefaultPersonas()` 逐欄一致
