# lobby/lobby-actor Specification

## Purpose

定義 `internal/lobby` 單一擁有者 Lobby Actor 之核心生命週期與節點級協調契約：涵蓋 Functional Options 建構與零單例依賴注入、強型別帳號查詢／登入／註冊／重複登入與在線人數上限、牌桌註冊表與解散自動回收、統一強型別事件流與慢消費者隔離、優雅關機，以及跨套件單向依賴邊界驗證。

## Requirements

### Requirement: 單一擁有者 Lobby Actor、依賴注入與零單例原則
系統 SHALL 透過 `NewLobby(ctx, accountStore, opts...)` 建立獨立的 Single-Owner Lobby Actor 實例，所有設定項皆採回傳錯誤的 Functional Options 於建構期驗證（無效參數、空 `ctx` 或 nil `accountStore` 立即回傳 `ErrInvalidConfig`）。`internal/lobby` MUST NOT 宣告套件層級可變單例，MUST NOT 直接匯入 `internal/store`、`internal/bot`、`gin`、`ginmill`、`go-kittyd`、`wish` 或 `bubbletea`。

#### Scenario: 建構期拒絕無效設定與空相依
- **WHEN** 呼叫端傳入 `nil` `AccountStore`、負數 `maxOnline` 或非正數 `eventBuffer` 呼叫 `NewLobby`
- **THEN** `NewLobby` 立即回傳匹配 `ErrInvalidConfig` 之錯誤且不啟動任何背景 goroutine

#### Scenario: 多個 Lobby 實例平行運行互不干擾
- **WHEN** 同一測試進程同時建立兩個 `Lobby` 實例並分別登入玩家與開桌
- **THEN** 兩者維持完全獨立的在線名單、牌桌註冊表與 Node Name，在 `-race` 檢測下零競態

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

### Requirement: 節點級牌桌註冊表與解散自動回收
`Lobby` SHALL 維護該節點所有開啟中與對局中之牌桌註冊表（以桌長帳號不分大小寫索引，並以節點名、進程啟動加密隨機世代碼與遞增序號配置跨重啟唯一之 `TableID`），將注入的 `HandSettler`、`BotFactory`、`BlockChecker` 與 `NodeName` 傳遞給新建之 `table.Table`。入座人數僅於 `Table.Join` 成功後反映；當任一牌桌因桌長離桌、斷線或關閉而解散（`<-tbl.Done()`）時，Lobby Actor MUST 自動自註冊表移除該桌、將仍掛載於該桌之連線切回閒置狀態並派發 `TableDetachedEvent`。

#### Scenario: 桌長離桌或斷線後自動清理牌桌註冊表
- **WHEN** 桌長 `Alice` 開桌且成員 `Bob` 加入後，`Alice` 執行 `/leave` 或意外斷線
- **THEN** 牌桌解散並自動自 `Lobby` 註冊表移除，`Alice` 與 `Bob` 的位置皆恢復為閒置並收到 `TableDetachedEvent`，之後 `/table` 與 `/free` 不再列出該桌

#### Scenario: 加入牌桌失敗不汙染會話位置與人數
- **WHEN** 閒置玩家嘗試加入密碼錯誤、已滿、不存在或存在黑名單衝突的牌桌
- **THEN** 該玩家維持閒置狀態，目標牌桌之已入座人數與座位分配維持不變

#### Scenario: 相同節點名稱重啟後開桌配置不同啟動世代之唯一 TableID
- **WHEN** 兩個先後建立之 `Lobby` 實例使用相同 `NodeName`（例如 `qkmj-node-1`）且各自開設第 1 張牌桌
- **THEN** 兩張牌桌取得包含不同啟動世代碼之唯一 `TableID`，不會在日誌或下游結算中重用相同 `TableID`

### Requirement: 統一強型別事件流與慢消費者隔離
每個 `ClientSession` SHALL 暴露唯讀且有界的 `Events() <-chan Event` 通道，僅傳遞封閉（sealed）強型別 `lobby.Event` 實作（絕不使用 `map[string]string` 作為事件載荷），並對該連線之指令回應與非同步通知維持 FIFO 順序。當某連線事件通道已滿且無法非阻塞投遞時，Lobby Actor MUST 觸發該慢消費者的強制斷線與離桌清理，確保不阻塞 Actor 主迴圈或其他在線玩家。

#### Scenario: 慢速連線事件通道溢位觸發單一會話隔離
- **WHEN** 某位在線玩家的 `ClientSession.Events()` 長期未消費並塞滿緩衝上限，同時大廳持續派發廣播或事件
- **THEN** Lobby Actor 將該慢速會話標記斷線、關閉其事件通道並清理其所在牌桌座位，其餘正常玩家的事件投遞與指令處理零阻塞

### Requirement: 優雅關機與 Composition Root 接線
呼叫 `Lobby.Close()` 或取消啟動 `ctx` 時，Lobby Actor MUST 停止接受新連線與指令、依序通知並斷開所有線上會話、關閉所有存活中的 `table.Table`（等待其停止所有 AI 與完成已提交結算）後才關閉 `Done()` 通道，且 `Close()` MUST 冪等。`cmd/qkmj` SHALL 透過 Consumer-Side Adapter 將 `store.Store` 與 `table.BotFactory` 注入 `Lobby` 並於進程終止時先關閉 `Lobby` 再關閉 `Store`。

#### Scenario: 伺服器優雅關機關閉全部牌桌與會話且無 goroutine 洩漏
- **WHEN** `Lobby` 上線多名玩家並開啟含 AI 之牌桌後呼叫 `Lobby.Close()`（或取消 `ctx`）
- **THEN** 所有會話收到關機斷線事件並關閉通道，所有牌桌與 AI goroutine 皆已終止，`<-lobby.Done()` 順利解除阻塞且後續操作回傳 `ErrLobbyClosed`

### Requirement: 自動化套件單向依賴邊界驗證
專案 SHALL 具備自動化 Go 測試驗證 `internal/*` 套件之實際匯入圖嚴格遵守 [architecture/spec.md](file:///home/antigravity/gjchentw/go-qkmj/openspec/specs/architecture/spec.md) 單向分層規則：`internal/rules` 不匯入任何其他 `internal/*` 套件；`internal/store` 不匯入 `table`/`bot`/`lobby`；`internal/table` 與 `internal/bot` 不匯入 `store`/`lobby`；`internal/lobby` 不匯入 `store`/`bot`；且所有核心層（`rules`、`store`、`table`、`bot`、`lobby`）皆不匯入 `gin`、`ginmill`、`go-kittyd`、`wish` 或 `bubbletea`。

#### Scenario: 執行測試自動驗證全專案分層零違規
- **WHEN** 執行 `go test ./...`（含 CI 與 `GOWORK=off` 模式）
- **THEN** 套件依賴邊界測試掃描 `internal/...` 所有非測試原始碼之 import 路徑並確認零反向依賴與零框架汙染
