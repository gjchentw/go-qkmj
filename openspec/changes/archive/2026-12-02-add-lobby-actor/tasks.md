# Tasks

## 1. 型別、錯誤、Port 介面與純函式斜線指令解析器

- [x] 1.1 以 TDD 建立 `internal/lobby/errors.go`、`internal/lobby/types.go`、`internal/lobby/ports.go` 與 `internal/lobby/events.go`（含從 1 開始的 `Role`/`Permission`/`Position`/`DisconnectReason` 列舉、Consumer-Side `AccountStore` 介面、Functional Options 建構驗證、sealed `Event` 型別與 `ClientSession`），並完成 `types_test.go` 驗證所有列舉、選項驗證與權限檢查；驗證 `go test -race -count=1 ./internal/lobby` 通過
- [x] 1.2 以 TDD 建立 `internal/lobby/command.go` 與 `internal/lobby/command_test.go`，實作純函式 `ParseCommand`（大小寫無關、全部經典指令與別名、現代指令 `/ai`/`/addbot`/`/delbot`/`/mute`/`/block`/`/unblock`/`/blocks`/`/broadcast`/`/kill`/`/ban`/`/unban`/`/role`/`/shutdown`、輸入邊界長度與控制字元驗證、以及廢除指令 `/num`/`/new`/`/show`/`/exec`/`/login`/`/sit`/`/preserve1` 歸類為 `UnknownCommand`）；驗證 `go test -race -count=1 ./internal/lobby` 通過

## 2. Single-Owner Lobby Actor、會話認證與牌桌註冊表

- [x] 2.1 以 TDD 實作 `internal/lobby/actor.go` 之核心 Single-Owner Actor 迴圈、`NewLobby`、`Close`/`Done` 優雅關機、`LookupAccount`、`Login`、`Register`、`ChangePassword`、`Disconnect`、`Summary`、重複登入處理（`ErrAlreadyOnline` 與 `forceKickDuplicate=true` 踢除舊連線）、`maxOnline` 上限與慢消費者強制隔離，並完成 `actor_test.go` 涵蓋並發登入、重複取代、慢消費者與優雅關機；驗證 `go test -race -count=1 ./...` 通過
- [x] 2.2 以 TDD 實作節點級牌桌註冊表與生命週期管理（`/serv`／`/open` 開桌、`/join` 密碼與黑名單驗證、`/leave` 成員離桌與桌長解散、`<-tbl.Done()` 非同步自動回收且保證冪等零重複 `TableDetachedEvent`、`/kick`、`/mute`、`/note`、`/ai`／`/addbot`、`/delbot`），並於 `table_commands_test.go` 驗證所有位置限制、未配置 AI 回報「目前未配置 AI 功能」與桌長斷線自動回收；驗證 `go test -race -count=1 ./...` 通過

## 3. 查詢、溝通、防串通與 RBAC 管理指令分派

- [x] 3.1 以 TDD 實作查詢指令（`/help` 不含管理指令、`/player`、`/table`、`/free`、`/lurker`、`/find` 含離線與查無此人、`/stat` 含真人與 `QKMJ0`–`QKMJ9`、`/who`）與溝通／個人指令（閒置一般文字不廣播並給提示、牌桌一般文字走已驗證會話 `Table.SendChat`、同桌 `/msg` 強制轉公開同桌對話、跨桌 `/msg` 與 `/invite` 受個人黑名單雙向過濾、`/block`/`/unblock`/`/blocks`、`/beep`、`/passwd` 派發 `PasswordPromptEvent`、`/quit`），並於 `commands_test.go` 覆蓋全部情境；驗證 `go test -race -count=1 ./...` 通過
- [x] 3.2 以 TDD 實作現代 RBAC 管理指令（`/broadcast`、`/kill`、`/ban` 支援時長／`perm` 並即刻踢除線上目標、`/unban`、`/role add|del` 並即時更新線上會話角色快取、`/shutdown` 呼叫優雅關機回呼）與未授權拒絕行為，並撰寫 `moderation_test.go` 驗證所有權限邊界；驗證 `go test -race -count=1 ./...` 通過

## 4. `cmd/qkmj` 組裝接線、架構分層邊界測試與整合驗證

- [x] 4.1 以 TDD 在 `cmd/qkmj` 新增 Consumer-Side Adapter（橋接 `*store.Store` 至 `lobby.AccountStore`、`table.HandSettler` 與 `table.BlockChecker`），於 `cmd/qkmj/main.go` 啟動並管理 `Lobby` Actor（支援 `/shutdown` 觸發優雅關機並確保關閉順序為 HTTP → `Lobby` → `Store`），並於 `cmd/qkmj/main_test.go` 補齊真實 SQLite + `Lobby` + `Table` + `Bot` 端對端整合測試；驗證 `go test -race -count=1 ./...` 通過
- [x] 4.2 新增 `cmd/qkmj/arch_test.go` 使用 `go/parser` 掃描 `internal/...` 所有非測試原始碼之 `import` 路徑，自動驗證 `architecture/spec.md` 單向依賴規則與核心層零框架汙染（`gin`、`ginmill`、`go-kittyd`、`wish`、`bubbletea`），並執行完整品質閘門（`make check`、`make coverage-check` `>= 90.0%`、`GOWORK=off make check`、`GOWORK=off make coverage-check`）與 5-axes 審查

## Workflow follow-up

- 完成實作、驗證與 5-axes 審查後，同步至 `openspec/specs/lobby/lobby-actor/spec.md` 與 `openspec/specs/lobby/session-commands/spec.md` 並封存 `add-lobby-actor`。
