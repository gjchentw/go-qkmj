# Proposal

## Why

`internal/rules`（純台灣 16 張麻將狀態機）與 `internal/store`（語意化原子持久化雙後端）皆已完成並歸檔；在進入大廳（`internal/lobby`）、AI 機器人（`internal/bot`）與終端機介面（`internal/tui`）之前，系統需要一層嚴格隔離的牌桌執行期協調者（`internal/table`），以 Single-Owner Actor 模型驅動四家開賽、思考計時、同步帳務結算、低介入牌桌自治，以及對真人與 AI 一視同仁的隱藏資訊過濾邊界。

## What Changes

- 建立 `internal/table` 套件，實作 Single-Owner Table Actor（每桌單一專屬 goroutine、強型別 `Command` / `Event`、Functional Options 建構與 `Close`/context 優雅關機），不宣告套件級單例，不匯入任何傳輸／TUI 框架，且透過 Consumer-Side Port 介面（`HandSettler`、`BotFactory`、`BlockChecker`）與外部解耦。
- 定義統一的 `table.Player` 介面與 `TableHandle`（或 `Command` 送出埠），使真人桌長、真人成員與 `internal/bot` AI 機器人共用完全相同的互動與事件接收契約。
- 實作牌桌生命週期與座位管理（`Open` / `Playing` / `Dissolved`）：桌長固定 1 號位、最小空位（2→3→4）補位、湊滿 4 席（真人與桌長主動加入之 AI）自動開打、成員離開或被踢時中止本局回退等人狀態、桌長離開或斷線即解散整桌並釋放所有 AI。
- 實作低介入牌桌自治機制（僅桌長可操作）：開桌與臨時切換之整桌靜音模式（`Muted`）、`/kick` 移出成員並對真人永久禁止重入同桌（不計入強跳，移出 AI 不列入禁重入名單）、可選私人密碼桌（常數時間驗證且對外僅暴露 `HasPassword`）、以及選配個人黑名單入桌檢查。
- 實作思考時間累計（無強制出牌／宣告逾時）與局末同步 `SettleHand` 結算（含唯一 `HandID`、來源節點名稱與失敗時中止本場防帳務脫鉤），以及中途強跳（僅限真人主動離開／斷線，排除被桌長踢出與 AI）寫入 `RecordAbandonedHand`。
- 實作視角過濾投影（Perspective Projector）與每位玩家之有界事件佇列：嚴格依 `rules.Event.Audience()` 與 `TargetSeat()` 派發事件、提供視角安全的 `PlayerView` 快照（於 `internal/rules` 補齊唯讀視角投影輔助方法以避免重複維護手牌狀態），並在慢消費者佇列溢位時非阻塞隔離並觸發該席斷線清理。

## Capabilities

### New Capabilities

- `table/table-actor`: 定義 Single-Owner Table Actor 的生命週期（`Open`/`Playing`/`Dissolved`）、1–4 號座位與 AI 補位語意、統一 `Player` 與外部 Consumer-Side Port 契約、低介入桌長自治（整桌靜音、`/kick` 禁重入同桌、私人密碼桌、黑名單阻擋）、思考計時、同步結算與強跳處理及優雅關機。
- `table/hidden-info-projection`: 定義統一 `Player` 視角過濾投影（事件路由與 `PlayerView` 快照零隱藏資訊外洩保證）、防禦性拷貝不變量，以及有界事件佇列與慢消費者非阻塞隔離機制。

### Modified Capabilities

<!-- 本變更未修改既有主規格之需求契約（僅於 internal/rules 新增唯讀視角投影查詢方法，對既有規則行為零變更） -->

## Impact

- **新增套件**：`internal/table`（`errors.go`、`types.go`、`ports.go`、`events.go`、`projector.go`、`actor.go`、`settlement.go` 與對應競態／洩漏單元測試）。
- **既有套件增量（純唯讀查詢）**：於 `internal/rules` 為 `MatchEngine` / `HandEngine` / `TurnEngine` 新增唯讀視角投影查詢方法，沿用既有 `SeatPublicView`、`PlayerPrivateView` 與 `ProjectMeld` 確保零狀態重複與零隱藏資訊外洩，不改變任何現有規則行為與簽章。
- **依賴關係**：`internal/table` 僅依賴 Go 標準庫與 `internal/rules`；測試階段可視需要引入 `go.uber.org/goleak`（或標準 goroutine 計數檢查）驗證零 goroutine 洩漏。無外部基礎設施或資料庫 Schema 變更。
- **UX 延後範圍**：斜線指令語法（如 `/bot`、`/mute`、密碼輸入提示等）保留給後續 `internal/lobby` 與 `internal/tui` 變更，不在本變更範圍內；真實 AI 決策演算法保留給後續 `internal/bot`（`bot/ai-player`）變更。
