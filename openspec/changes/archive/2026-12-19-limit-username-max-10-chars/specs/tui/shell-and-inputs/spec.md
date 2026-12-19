# Delta for tui/shell-and-inputs

## ADDED Requirements

### Requirement: 登入帳號輸入長度上限與格式提示
`internal/tui` 於登入帳號輸入階段（`PhaseWaitName`）SHALL 限制最多輸入 10 個字元，且當底層回傳 `ErrInvalidUsername` 時，MUST 顯示「帳號名稱格式不合法（限 1–10 位英數字）」。10 字元帳號於牌桌右側玩家列表與四圈統計畫面皆 MUST 完整顯示不被截斷。

#### Scenario: 帳號輸入列限制最多 10 字元且 10 字元帳號在牌桌完整顯示
- **WHEN** 玩家於登入畫面貼上 12 字元帳號名稱，以及使用 10 字元帳號進入牌桌與四圈統計畫面
- **THEN** 帳號輸入列僅保留前 10 字元；牌桌右側與四圈統計皆完整呈現該 10 字元帳號無截斷
