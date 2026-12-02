# Design

## Context

`go-qkmj` 目前已完成底層四個領域（`internal/rules`、`internal/store`、`internal/table`、`internal/bot`）與 GitHub Actions CI/CD 管線，並強制維持 `90.0%` 以上語句覆蓋率與零反向依賴分層架構。變更動機見 [proposal.md](proposal.md)，完整行為契約見 [specs/lobby/lobby-actor/spec.md](specs/lobby/lobby-actor/spec.md) 與 [specs/lobby/session-commands/spec.md](specs/lobby/session-commands/spec.md)。

## Goals / Non-Goals

**Goals:**
- 以與 `internal/table` 完全對稱的 Single-Owner Actor 風格打造 `internal/lobby`：單一 goroutine 維護所有連線與牌桌註冊表狀態，無全域單例、無細粒度鎖死鎖風險。
- 徹底落實 `golang-design-patterns`：Consumer-Side Port 介面、回傳錯誤的 Functional Options、從 1 開始的型別列舉（0 為 Unknown sentinel）、純函式 `ParseCommand`、封閉式（sealed）強型別 `Event`、明確逾時與有界資源。
- 確保 `Lobby` Actor 與 `Table` Actor 之間零互鎖（Deadlock-Free）且 `Table` 任意時刻解散皆能可靠回收。
- 在 `cmd/qkmj` 完成真實 `Store` → `Lobby`/`Table` Adapter 接線，並以自動化架構依賴測試保護 `internal/*` 分層不變量。

**Non-Goals:**
- 本次不實作 `internal/tui` 終端介面（一問一答登入畫面、80×24 牌桌畫布與鍵盤模式），亦不新增 `bubbletea`、`wish`、`gin`、`go-kittyd` 依賴。
- 不實作跨節點即時在線名單／跨節點牌桌同步（延續 `architecture/spec.md` 每節點獨立 Lobby & Table Actors、共享持久化儲存之設計）。

## Decisions

### Decision 1: Consumer-Side Port 設計（`internal/lobby/ports.go`）
- **選擇**：在 `internal/lobby` 定義獨立的值型別（`AccountInfo`、`AccountRank`、`AuthOutcome`、`Role`、`Permission`、`UserPreferences`）與 `AccountStore` 介面，涵蓋 `GetAccount`、`CreateAccount`、`Authenticate`、`ChangePassword`、`GetAccountRank`、`GetPreferences`、`SavePreferences`、`BlockUser`、`UnblockUser`、`IsBlocked`、`ListBlockedUsers`、`AssignRole`、`RevokeRole`、`BanAccount`、`UnbanAccount`；由 `cmd/qkmj` 以薄型 Adapter 包裝 `*store.Store` 並注入。
- **理由**：讓 `internal/lobby` 完全不匯入 `internal/store`（遵守 `architecture/spec.md` 圖示之虛線 Port 依賴），測試時只需輕量記憶體 fake 即可 100% 覆蓋各種錯誤、延遲與權限情境；同時保留 `table.HandSettler`、`table.BotFactory` 與 `table.BlockChecker` 直接以 `table` 公開介面注入（因為 `lobby` 本身就依賴 `table`）。
- **替代方案**：讓 `internal/lobby` 直接匯入 `internal/store` 共用 struct。會違反 `architecture/spec.md` 單向與 Port 隔離設計，故不採用。

### Decision 2: 避免 Actor 死鎖與長時 I/O 阻塞的併發邊界
- **選擇**：
  1. **認證／密碼雜湊移出 Actor 主迴圈**：`Argon2id` 雜湊與資料庫 I/O（`LookupAccount`、`Login`、`Register`、`ChangePassword`）耗時數十毫秒且為並行安全，先在呼叫端 goroutine 加上 `storeTimeout` 執行 `AccountStore` 呼叫，驗證成功後才送入 Lobby Actor 原子檢查 `maxOnline`、重複登入與註冊 `ClientSession`。
  2. **牌桌操作加上界逾時與非同步解散監聽**：每建立一張 `table.Table`，啟動一條極輕量生命週期 watcher goroutine（由 `Lobby` 的 `wg.Go` 追蹤），單純等待 `<-tbl.Done()` 後透過非阻塞／context-guarded 指令通知 Lobby Actor 回收該桌；呼叫 `Table.Close()` 或 `Table.Leave()` 時，若需避免重入阻塞，均先更新或卸離參考並於有限逾時內完成。
  3. **慢消費者隔離**：每次向 `ClientSession` 投遞事件時採 `select { case ch <- ev: default: markSlow(...) }`；Actor 在每個迴圈步驟後統一批次清理被標記之慢消費者（關閉其事件通道、移除在線表並離桌），與 `internal/table/projector.go` 模式一致。
- **理由**：若在單一 Lobby Actor goroutine 內同步執行 `Argon2id`（~50ms/次），高併發登入將瞬間卡死所有在線玩家的 `/table` 與 `/msg`；把 CPU/DB 密集驗證留在 Actor 外部、僅把記憶體狀態轉移留在 Actor 內，同時兼顧高吞吐與零資料競態。
- **替代方案**：全部 `AccountStore` 呼叫塞進單一 Actor goroutine，或改用全域 `sync.RWMutex` 保護 Lobby 狀態。前者會有嚴重 head-of-line blocking，後者在重複登入踢線＋牌桌離座＋解散回呼交叉時極易發生鎖順序死鎖，故不採用。

### Decision 3: 純函式 `ParseCommand` + 強型別 Command / Sealed Event 模型
- **選擇**：
  - `ParseCommand(raw string) Command` 為純函式（輸入規範化：移除首尾換行、驗證不可含控制字元與長度上限 512 runes）：
    - 非 `/` 開頭 → `ChatCommand{Text}`
    - `/` 開頭 → 依不分大小寫指令表解析為對應強型別 Command（如 `ServCommand{Password}`、`JoinCommand{Host, Password}`、`MsgCommand{Target, Text}`、`BanCommand{Target, Duration, Permanent, Reason}`、`RoleCommand{Add, Target, Role}`、`MuteCommand{Mode}`、`BeepCommand{Mode}` 等）；未知與廢除指令（`/num`、`/new`、`/show`、`/exec`、`/login`、`/sit`、`/preserve1`）統一解析為 `UnknownCommand{Name}`。
  - 所有回應與推播實作未匯出標記方法 `lobbyEvent()` 的 sealed `Event` 介面（含 `NoticeEvent`、`HelpEvent`、`PlayerListEvent`、`TableListEvent`、`FindEvent`、`StatEvent`、`WhoEvent`、`BlockListEvent`、`WhisperEvent`、`InviteEvent`、`BroadcastEvent`、`TableAttachedEvent`、`TableDetachedEvent`、`PasswordPromptEvent`、`DisconnectedEvent`），絕不使用 `map[string]string`。
- **理由**：讓 `ParseCommand` 可獨立以表驅動測試涵蓋所有指令、別名與邊界輸入；統一走 `ClientSession.Events()` 保證 TUI 只需要單一事件訂閱迴圈且訊息順序嚴格 FIFO。
- **替代方案**：在 `ExecuteLine` 直接以 `strings.Split` 搭配大型 `switch` 處理並回傳純文字切片。會喪失型別安全，且未來 `internal/tui` 無法針對表格／切頁／改密碼模式做結構化渲染，故不採用。

### Decision 4: `cmd/qkmj` 接線與自動化分層邊界測試（`cmd/qkmj/arch_test.go`）
- **選擇**：
  - 在 `cmd/qkmj` 建立 `storeAdapter`（實作 `lobby.AccountStore`、`table.HandSettler` 與 `table.BlockChecker`），於 `runWithBuildInfo` 啟動 `Lobby` Actor（注入 `NodeName`、`storeAdapter`、`botFactory` 與觸發 `cancel()` 的 `shutdownFn`），於收到終止訊號或 `/shutdown` 時依序關閉：先關閉 HTTP health server → `lobby.Close()`（關閉所有會話、牌桌與 AI）→ `defer st.Close()`。
  - 新增 `cmd/qkmj/arch_test.go` 使用標準庫 `go/parser` + `go/token` 直接掃描 `internal/...` 所有非 `_test.go` 檔案的 `import` 宣告（零外部工具依賴、執行時間 `< 50ms`、在 `GOWORK=off` 下完全可靠），強制驗證 `architecture/spec.md` 的允許依賴矩陣與禁用框架清單。
- **理由**：將架構不變量編碼為每次 `go test` 與 CI 必跑的自動化防線，並確保 `cmd/qkmj` 已實際驗證 `store` + `table` + `bot` + `lobby` 四層整合無縫接軌。
- **替代方案**：使用 `exec.Command("go", "list", ...)` 或外部 `depguard` 設定。`go/parser` 零外部程序啟動開銷、不吃 `os/exec` 且直接讀取檔案 AST 最快最穩定。

## Risks / Trade-offs

- **[Risk] 登入時 `Authenticate` 在 Actor 外部執行，兩條相同帳號的並發登入可能同時通過密碼驗證後才進入 Actor**
  → **Mitigation**：Actor 註冊階段採原子化單執行緒判定：第一條成功上線，第二條若 `forceKickDuplicate=false` 即立即回傳 `ErrAlreadyOnline`（不遺留孤兒 session）；若 `forceKickDuplicate=true` 則原子取代第一條並送出 `DisconnectedEvent{Reason: DisconnectDuplicateLogin}`。
- **[Risk] 玩家在 `Lobby.ExecuteLine` 執行 `/leave` 或 `/kick` 觸發 `Table.Close()` 時，同時 `tbl.Done()` watcher 也向 Lobby 派發回收指令，可能造成重複 `TableDetachedEvent`**
  → **Mitigation**：每張牌桌在註冊表以唯一 `tableID` 追蹤；卸離會話與移除註冊表條目皆比對 `sess.tableID == tableID`，確保冪等、絕不對同一會話發送兩次 `TableDetachedEvent`，且不會誤刪桌長重新開張的新桌。
- **[Risk] 離線玩家管理指令（如 `/ban`）或查詢指令（如 `/stat`、`/find`、`/block`）需要呼叫 `AccountStore`，若 DB 短暫卡頓可能延遲 Actor**
  → **Mitigation**：所有 `AccountStore` 呼叫一律套用可設定之 `storeTimeout`（預設 `3s`），並對純查詢／寫庫後再通知 Actor 的操作（如 `/stat`、`/block`、`/unblock`、`/blocks`、`/ban`、`/unban`、`/role`）於呼叫端 goroutine 先驗證權限與執行 DB 呼叫，再將極短的記憶體狀態同步／推播送入 Actor，保持 Actor 主迴圈始終毫秒級回應。

## Migration Plan

1. 依 TDD 順序（RED → GREEN → REFACTOR）實作 `internal/lobby` 各元件與單元／整合測試（涵蓋真實 `internal/table` + 真實 `internal/store` SQLite + `internal/bot` 整合流程）。
2. 於 `cmd/qkmj` 接線 `storeAdapter` 與 `Lobby` Actor（含優雅關機與 `/shutdown` 觸發測試），並加入 `cmd/qkmj/arch_test.go` 分層邊界測試。
3. 執行完整品質閘門（`make check`、`make coverage-check >= 90.0%`、`GOWORK=off make check`、`GOWORK=off make coverage-check`）與 5-axes 程式碼審查後同步並封存規格。
