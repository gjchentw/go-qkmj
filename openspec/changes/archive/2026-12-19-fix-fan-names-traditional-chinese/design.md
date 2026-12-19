# Design: 全面修正台型名稱中的簡體與轉換誤字

## 1. `internal/rules/scoring.go` 顯示名稱修正對照

| `FanID` | 修正前 | 修正後 |
|---|---|---|
| `FanKongFlowerWin` | `"杠上開花"` | `"槓上開花"` |
| `FanRobKong` | `"搶杠"` | `"搶槓"` |
| `FanFourKongs` | `"四杠子"` | `"四槓子"` |
| `FanThreeKongs` | `"三杠子"` | `"三槓子"` |
| `FanPureOutsideHand` | `"純全帶麼"` | `"純全帶么"` |
| `FanMixedOutsideHand` | `"混全帶麼"` | `"混全帶么"` |

## 2. 測試與驗證設計

- 在 `internal/rules/scoring_samples_test.go` 新增 `TestScore_TraditionalChineseFanNames`，針對上述 6 種台型呼叫 `rules.Score` 並驗證 `Fan.Name` 不含 `"杠"` 或 `"麼"` 且精確等於目標正體中文名稱。
- 同步清理 `scoring_samples_test.go` 與 `turn_test.go` 中的舊測試名稱／註解。
