# Proposal

## Why

`go-qkmj` 已完成底層四個領域（`internal/rules`、`internal/store`、`internal/table`、`internal/bot`），但尚缺少節點級協調核心 `internal/lobby`，導致尚未能管理玩家連線會話、多桌註冊表、斜線指令路由與個人／RBAC 管理功能。現在正是依 [architecture/spec.md](file:///home/antigravity/gjchentw/go-qkmj/openspec/specs/architecture/spec.md) 分層路線圖建立 `lobby/*` 能力、接線至 `cmd/qkmj` 並以自動化測試鎖住套件單向依賴邊界的時機，為接下來的 `internal/tui` 與雙入口（SSH / Web）奠定強型別互動基礎。

## What Changes

- 新增 `internal/lobby` 套件實作 Single-Owner **Lobby Actor**，管理單一節點內的線上會話（`ClientSession`）、連線人數上限、重複登入處理（`forceKickDuplicate`）、Node Name、牌桌註冊表（建立、查詢、加入、離開、自動回收已解散牌桌）、慢消費者隔離與優雅關閉。
- 透過 Consumer-Side Port 介面（`AccountStore` 等）抽象帳號認證、註冊、戰績／排名查詢、改密碼、偏好設定、黑名單與 RBAC 管理操作，嚴格遵守單向依賴規則（不直接匯入 `internal/store`、`internal/bot` 或任何 TUI／HTTP／SSH 框架，且無全域單例）。
- 實作純函式斜線指令解析器 `ParseCommand` 與強型別指令分派層，提供完整經典 QKMJ 指令（`/help`、`/player`、`/table`、`/free`、`/lurker`、`/find`、`/stat`、`/who`、`/serv`／`/open`、`/join`、`/leave`、`/kick`、`/invite`、`/note`、`/msg`、`/beep`、`/passwd`、`/quit`）與現代擴充指令（`/ai`／`/addbot`、`/delbot`、`/mute`、`/block`、`/unblock`、`/blocks`、以及 RBAC 管理指令 `/broadcast`、`/kill`、`/ban`、`/unban`、`/role`、`/shutdown`）；不沿用原版不安全或廢除指令（`/num`、`/new`、`/show`、`/exec`、`/login`、`/sit`、`/preserve1`）。
- 設計統一且封閉的強型別 `lobby.Event` 事件流（含 FIFO 順序保證），同時保留 `LookupAccount`、`Login`、`Register`、`ChangePassword`、`Summary`、`Disconnect`、`Close` 等直接回傳型別結果之方法，供未來 `internal/tui` 以單一事件消費迴圈驅動介面。
- 於 `cmd/qkmj` 新增 Consumer-Side Adapter 橋接 `internal/store` 與 `internal/table`／`internal/lobby`，完成 `Lobby Actor` 啟動組裝與優雅關機，並新增自動化套件單向依賴邊界測試驗證整個 `internal/*` 符合 `architecture` 總綱。

## Capabilities

### New Capabilities
- `lobby/lobby-actor`: 定義單一擁有者 Lobby Actor 之生命週期、強型別帳號認證／註冊／重複登入與人數上限管理、節點級牌桌註冊表與自動解散回收、慢消費者隔離、強型別事件投影與優雅關機。
- `lobby/session-commands`: 定義純函式斜線指令解析、玩家位置權限規則、經典查詢／牌桌／溝通指令、同桌 `/msg` 防串通轉公開、黑名單過濾、現代 AI／靜音／黑名單／RBAC 管理指令以及廢除指令拒絕行為。

### Modified Capabilities
<!-- 無既有主規格需求異動 -->

## Impact

- **新增套件與檔案**：`internal/lobby/*`（Actor、Ports、Commands、Parser、Events、Errors 與完整單元／整合測試）
- **調整檔案**：`cmd/qkmj/main.go`、`cmd/qkmj/main_test.go`（新增 `store` → `lobby`/`table` adapter、`Lobby` 啟動與優雅關機組裝）與新增 `cmd/qkmj/arch_test.go`（套件單向依賴邊界自動化測試）
- **外部依賴與 `go.mod`**：零新增外部套件依賴，維持純 Go 與 `GOWORK=off` 獨立建置相容性，並維持全專案 `>= 90.0%` 覆蓋率門檻。
