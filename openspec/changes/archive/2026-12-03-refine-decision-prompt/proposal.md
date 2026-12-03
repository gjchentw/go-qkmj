# Proposal

## Why

實測 `gemini-decision-1` 於 29 個台灣 16 張麻將對照局面時，現行指示僅泛稱「considering shanten, ukeire, and safety」且未明定優先順序，導致模型即使在無人立直的局面也常為了過度防守而放棄聽牌（17 題僅對 9 題）或放過能降向聽的吃碰（6 題僅對 3 題）；此外，鳴牌「過」選項的提示固定寫成 `保持門清/現狀向聽%d`，不僅誘導模型傾向不鳴牌，在已有副露時內容亦不正確。

## What Changes

- **明確優先順序的 Decision API 指示文字（`internal/bot/google.go`）**：
  - 依「請求實際是否附帶中括號本機提示（`IncludeHints && hasAnyHint`）」切換兩組英文具名指示常數：
    - **含提示版**：採用已於 29 局面實測全數達標且在對手立直高危險時仍能理性棄和的英文指示，明定 `(1) 行動後向聽數最低（聽牌優於向聽1、鳴牌偏好向聽下降）→ (2) 同向聽取有效進張較多 → (3) 安全度僅供平手比較`，並限定僅於輸入含 `有他家已宣告立直` 警告時才允許為了安全接受較高向聽數。
    - **無提示版（`WithIncludeHints(false)` 或無任何 hint）**：移除「bracketed hint」描述，但保留相同三段優先順序與僅對手立直才考慮棄和的例外規範。
- **修正鳴牌「過」選項提示用語（`internal/bot/heuristic.go`）**：
  - 將 `BuildClaimRequest` 內 `claim_pass` 的提示由 `保持門清/現狀向聽%d` 改為 `現狀向聽%d`，並統一 `case rules.ClaimPass` 與防禦性補齊（`if !hasClaimPass(opts)`）兩處路徑，在 `includeHints == true` 時一致輸出 `現狀向聽%d`。
- **離線單元測試字面契約綁定（`internal/bot/*_test.go`）**：
  - 透過離線單元測試鎖定 `Instructions` 引用的字面（`聽牌`、`向聽`、`有效進張`、`有他家已宣告立直`）與 `FormatHint`／`formatBoardContext` 輸出一致，並驗證 `IncludeHints` 開關與無 hint 請求之指示切換及「過」選項不再出現「保持門清」（不新增呼叫真實外部 API 的迴歸測試或腳本）。

## Capabilities

### New Capabilities
<!-- 無新增獨立 capability，屬於既有 AI 玩家決策提示與本機特徵提示規格之精煉 -->

### Modified Capabilities
- `bot/ai-player`: 明定送往 Google Decisions API 的指示文字須具備明確優先順序與「僅對手立直才考慮棄和」原則、依是否附帶本機特徵提示切換對應指示，並移除鳴牌「過」選項中誤導且不正確的「保持門清/」前綴。

## Impact

- 受影響套件與檔案：
  - `internal/bot/google.go`、`internal/bot/google_test.go`
  - `internal/bot/heuristic.go`、`internal/bot/heuristic_test.go`
- 僅調整送往 Decision API 的提示文字與離線單元測試，不變更決策流程、不變更本機啟發式規則策略、零新增外部相依。
