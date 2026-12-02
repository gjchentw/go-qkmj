# Spec Delta

## MODIFIED Requirements

### Requirement: 強型別認證、註冊、重複登入與連線數上限
`Lobby` SHALL 提供強型別認證入口（`LookupAccount`、`Login`、`Register`、`ChangePassword`、`Disconnect`）與線上會話偏好讀取（`SessionPreferences`），由上層 TUI 驅動一問一答介面。登入或註冊成功時載入帳號角色、救濟狀態與個人偏好（含預設附註、提示音、牌面配色、顯示設定與功能鍵，隨 `AuthOutcome.Preferences` 回傳且不增加額外資料庫查詢），並建立具唯一識別碼與有界事件通道之 `ClientSession`。同一帳號已在線且未指定強制取代時，MUST 回傳 `ErrAlreadyOnline`；指定 `forceKickDuplicate=true` 時 MUST 中斷舊連線（通知被重複登入取代並清理所在牌桌）再完成新登入。在線人數達 `maxOnline` 時 MUST 拒絕新連線並回傳 `ErrServerFull`。

#### Scenario: 同一帳號重複登入與強制踢除舊連線
- **WHEN** `Alice` 已登入在線，另一連線以正確密碼呼叫 `Login`（`forceKickDuplicate=false`），隨後改以 `forceKickDuplicate=true` 重試
- **THEN** 第一次呼叫回傳 `ErrAlreadyOnline` 且原連線不受影響；第二次呼叫中斷舊連線（舊連線收到 `DisconnectedEvent` 並完成離桌清理）後成功建立新 `ClientSession`

#### Scenario: 線上人數達上限時拒絕新登入
- **WHEN** `Lobby` 設定 `maxOnline=2` 且已有 2 名玩家登入，第 3 名玩家嘗試登入或註冊
- **THEN** 系統拒絕建立會話並回傳 `ErrServerFull`，既有 2 名玩家不受影響

#### Scenario: 登入與線上查詢回傳個人偏好供 TUI 套用
- **WHEN** `Alice` 事先儲存自訂顯示與提示音偏好並呼叫 `Login`（或登入後呼叫 `SessionPreferences`）
- **THEN** `AuthOutcome.Preferences` 與 `SessionPreferences` 皆回傳該玩家最新偏好，且上層 TUI 無須直接存取 `internal/store`
