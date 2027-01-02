# Spec Delta

## ADDED Requirements

### Requirement: 可注入之 AI 人設解析器與部分覆寫合併驗證
`internal/bot` SHALL 提供 `DefaultPersonas()`、`WithPersona(Persona)`、`WithPersonaResolver(PersonaResolver)` 及 `PersonaOverride` 合併驗證函式（如 `MergePersonaOverrides`），且 `Pool.AcquireBot` MUST 於每次建構 `Bot` 時透過注入之解析器取得最新 `Persona`（未設定時退回 `PersonaFor`）。覆寫鍵名 SHALL 大小寫不敏感對應內建 `QKMJ0`–`QKMJ9`，未指定之角色或未填欄位保留內建預設；未知帳號名、重複大小寫鍵名、`Talkativeness` 超出 `[0.1, 2.0]` 或 NaN／Inf MUST 回傳包裝 `ErrInvalidConfig` 之錯誤。

#### Scenario: 部分覆寫單一角色部分欄位並保留其餘內建預設
- **WHEN** 僅針對 `qkmj0` 覆寫 `Title` 與 `SpeechStyle`，未覆寫 `Background`、`Personality`、`Examples`、`Talkativeness` 及其他 9 位角色
- **THEN** 合併結果中 `QKMJ0` 套用新 `Title` 與 `SpeechStyle` 且保留其餘內建欄位，`QKMJ1`–`QKMJ9` 維持完整內建預設

#### Scenario: 拒絕未知角色名、大小寫重複鍵名與非法健談度
- **WHEN** 以 `QKMJ10`、同時含 `QKMJ0` 與 `qkmj0`，或 `Talkativeness = -0.5`／`2.5`／`NaN` 呼叫合併驗證
- **THEN** 一律回傳包裝 `ErrInvalidConfig` 的明確錯誤

#### Scenario: Pool.AcquireBot 每次入座動態解析最新人設
- **WHEN** `Pool` 注入 `WithPersonaResolver` 且執行期間解析器切換回傳新人設後呼叫 `AcquireBot`
- **THEN** 新建 `Bot` 使用最新解析之 `Persona`（含對應 `Talkativeness` 與提示詞內容）

### Requirement: 自訂人設消毒與系統提示詞安全上限（480 字元）
自訂 `Persona` 合併驗證 SHALL 清除控制字元、將換行摺疊為單行空白、拒絕空白 `Title` 或單欄超限，並確認以 `BuildBanterPrompts` 組合後之 `SystemInstruction` 不超過 `MaxCustomBanterSystemPromptRunes`（`480` 字元；內建 10 組人設仍維持 `MaxBanterSystemPromptRunes = 380` 字元上限）。4 條核心安全與台灣麻將用語規則 MUST 永遠由程式碼固定附加，外部人設資料不得覆寫或關閉。

#### Scenario: 自訂人設超過 480 字元上限遭拒絕且保留安全規則
- **WHEN** 站長提供超長 `Background` 與 `Personality` 使組合後 `SystemInstruction` 超過 `480` 字元
- **THEN** 合併驗證回傳包裝 `ErrInvalidConfig` 之超限錯誤；合規自訂人設（`<= 480` 字元）則順利通過且 `SystemInstruction` 仍完整包含 4 條核心規則與台灣麻將用語禁令
