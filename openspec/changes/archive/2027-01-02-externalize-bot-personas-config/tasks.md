# Tasks

## 1. `internal/bot` 人設覆寫合併、安全驗證與動態解析器（Go TDD）

- [x] 1.1 先於 `internal/bot/banter_test.go` 撰寫失敗測試（RED）：驗證 `DefaultPersonas()`、`PersonaOverride` 與 `MergePersonaOverrides` 支援部分角色與部分欄位覆寫（大小寫不敏感對應 `QKMJ0`–`QKMJ9`、支援 `Examples` 清空與替換），拒絕未知帳號名、大小寫重複鍵名、空白 `Title`、空白範例項目、非法 `Talkativeness`（非 finite 或超出 `[0.1, 2.0]`）、單欄超限及組合後 `SystemInstruction > 480` 字元（內建 10 組維持 `<= 380` 字元），並過濾控制字元與換行且保留 4 條核心安全規則；再實作 `internal/bot/types.go` 與 `internal/bot/banter.go`，執行 `make test-race` 驗證轉綠（GREEN）
- [x] 1.2 先於 `internal/bot/bot_test.go` 與 `internal/bot/pool_test.go` 撰寫失敗測試（RED）：驗證 `WithPersona(Persona)` 可覆寫單一 `Bot` 人設（拒絕無效人設回傳 `ErrInvalidConfig`），以及 `WithPersonaResolver(PersonaResolver)` 於 `Pool.AcquireBot` 每次入座動態取得最新人設（包含 `Talkativeness` 與提示詞同步生效，且未設定時維持 `PersonaFor` 預設行為）；再實作 `internal/bot/bot.go` 與 `internal/bot/pool.go`，執行 `make test-race` 驗證轉綠（GREEN）

## 2. `cmd/qkmj` YAML/JSON 外部人設載入器、熱重載與範例檔（Go TDD）

- [x] 2.1 先於 `cmd/qkmj/personas_test.go` 與 `cmd/qkmj/main_test.go` 撰寫失敗測試（RED）：驗證（1）`--bot-personas-file` 與 `QKMJ_BOT_PERSONAS_FILE` 旗標優先序與預設空字串行為；（2）啟動時無論是否設定 `GEMINI_API_KEY` 皆對不存在檔案、超過 `64 KiB`、非法 YAML/JSON、未知欄位（如 `speechStyle`）、未知角色或超過 480 字元上限立即 fail-fast；（3）支援標準 JSON 與部分欄位覆寫；（4）執行期更新合法檔案於下次 `AcquireBot` 熱重載生效，事後改壞檔案時記錄 warning 並沿用上一份有效設定不中斷服務；再將 `github.com/goccy/go-yaml` 升為 `go.mod` 直接依賴並實作 `cmd/qkmj/personas.go` 與 `cmd/qkmj/main.go`，執行 `make test-race` 驗證轉綠（GREEN）
- [x] 2.2 建立完整範例檔 `deploy/bot-personas.example.yaml`（含繁體中文欄位說明、480 字元與熱重載注意事項及內建 10 組人設），於 `cmd/qkmj/personas_test.go` 新增同步驗證測試確認範例檔通過嚴格載入器且與 `bot.DefaultPersonas()` 逐欄一致，並同步更新 `.env.example`、`compose.yaml`（註解掛載範例，不影響 `docker compose config --services`）與 `docs/deployment.md`，執行 `make test-race` 驗證轉綠（GREEN）
- [x] 2.3 撰寫正體中文專章 `docs/bot-personas.md`（涵蓋站長維運與 Docker 目錄掛載熱重載實戰、`docker logs` 驗收與排錯對照表、480 字元預算拆解、`SanitizeBanter` 避雷詞彙、`talkativeness` 體感配比、部分覆寫主題範例與外部 LLM 輔助生成 Prompt），並於 `docs/deployment.md`、`README.md` 與 `README.en.md` 補齊雙向連結，最後驗證所有範例與 OpenSpec 規格一致

## 3. 整合驗證與封存前檢查

- [x] 3.1 執行 `make check` 與 `GOWORK=off make check`，確認格式、靜態檢查、lint、架構邊界測試（`arch_test.go`）與測試覆蓋率（含 `-race`）皆全數通過
- [x] 3.2 針對完整 `git diff` 執行五軸程式碼審查（Correctness、Readability、Architecture、Security、Performance）並解決所有 Critical／High 發現

## Workflow follow-up

- 審查與驗證全數通過後執行 `openspec archive externalize-bot-personas-config --yes` 封存並同步主規格。
