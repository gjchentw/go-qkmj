# Proposal: 全面修正台型名稱中的簡體與轉換誤字（「杠」→「槓」、「帶麼」→「帶么」） (`fix-fan-names-traditional-chinese`)

## Why

經全面盤點 `internal/`、`cmd/` 與 `openspec/specs/`，除了先前已修正的「斷麼九 → 斷么九」外，`internal/rules/scoring.go` 仍有 **6 個台型顯示名稱**存在簡體中文或簡轉繁常見誤字：

1. **「杠」（簡體／日文漢字）誤用，應為「槓」**：
   - `FanKongFlowerWin`：`"杠上開花"` → `"槓上開花"`
   - `FanRobKong`：`"搶杠"` → `"搶槓"`
   - `FanFourKongs`：`"四杠子"` → `"四槓子"`
   - `FanThreeKongs`：`"三杠子"` → `"三槓子"`
   （專案其餘位置如 `暗槓`、`明槓`、`加槓`、`四槓流局` 皆已使用正體「槓」字。）
2. **「麼」誤用，應為「么」**：
   - `FanPureOutsideHand`：`"純全帶麼"` → `"純全帶么"`
   - `FanMixedOutsideHand`：`"混全帶麼"` → `"混全帶么"`
   （與 `斷么九`、`九么九和`、`么九牌` 用字一致。）

此外，`internal/rules/scoring_samples_test.go` 亦殘留上述舊測試名稱（含 `A05_斷麼九`）。

## What Changes

1. **修正台型顯示名稱（`internal/rules/scoring.go`）**：
   - 將 `"杠上開花"`、`"搶杠"`、`"四杠子"`、`"三杠子"`、`"純全帶麼"`、`"混全帶麼"` 分別正名為 `"槓上開花"`、`"搶槓"`、`"四槓子"`、`"三槓子"`、`"純全帶么"`、`"混全帶么"`。
2. **更新與新增測試（`internal/rules/scoring_samples_test.go`）**：
   - 更新 `A05`、`A17`、`A18`、`A22`、`A23`、`A24`、`A43`、`C01` 測試案例名稱。
   - 新增測試明確驗證上述 6 個台型回傳之 `Fan.Name` 皆為正體中文正確用字。
3. **同步規格（`openspec/specs/rules/scoring/spec.md`）**：
   - 更新「情境台型」、「刻子與槓台型」、「花色與么九台型」表格與 Purpose 中的用字。

## Capabilities

### Modified Capabilities
- `rules/scoring`：將所有含「杠」與「帶麼」之台型名稱正名為「槓」與「帶么」。

## Impact

- **受影響檔案**：`internal/rules/scoring.go`、`internal/rules/scoring_samples_test.go`、`openspec/specs/rules/scoring/spec.md`（於 archive 時同步）。
- **In-Scope**：僅修正上述 6 個台型顯示名稱、測試案例名稱與對應 `Fan.Name` 斷言。
- **Out-of-Scope**：不修改任何計台條件、台數或取代規則。
