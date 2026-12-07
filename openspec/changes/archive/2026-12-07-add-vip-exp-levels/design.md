# Design

## Context

詳見 [proposal.md](file:///home/antigravity/gjchentw/go-qkmj/openspec/changes/add-vip-exp-levels/proposal.md)。

`go-qkmj` 透過 [`cmd/qkmj/arch_test.go`](file:///home/antigravity/gjchentw/go-qkmj/cmd/qkmj/arch_test.go#L23-L32) 強制執行單向套件依賴矩陣：`internal/rules` 與 `internal/store` 皆不得匯入其他 `internal/*` 套件；`internal/table` 僅匯入 `rules`；`internal/lobby` 僅匯入 `rules` 與 `table`；`internal/tui` 匯入 `rules`、`table`、`lobby`；跨層邊界由 `cmd/qkmj` 以 Consumer-Side Port 接線。

同時，`internal/rules` 的 [`MatchEngine`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/match.go#L32) 已內建 `WithStakes(base, perFan)`，`internal/store` 的 [`SettleHand`](file:///home/antigravity/gjchentw/go-qkmj/internal/store/settlement.go#L22-L83) 已在執行原子 `ExecBatch` 前載入四家帳號列（`loadAccountRowByLower`），而 [`internal/lobby/table_commands.go`](file:///home/antigravity/gjchentw/go-qkmj/internal/lobby/table_commands.go#L41) 在 `/serv` 與 `/join` 前已透過 `AccountStore.GetAccount` 抓取最新帳號資料。

## Goals / Non-Goals

**Goals:**
- 將 0.95p4+ 六階 VIP 等級表、經驗值增量公式與底／台資格判定收斂為單一純領域事實來源（`internal/rules/vip.go`），零重複定義、零漂移。
- 資料庫僅持久化 `accounts.exp`（單一來源，不另存可能與 `exp` 脫鉤的 `level` 欄位），相容本機 SQLite 與生產 rqlite 遷移。
- 結算落盤當下即時偵測升等並發送強型別 `table.LevelUpEvent`，無須玩家重登即可使用新上限開桌／進桌。
- `/serv` 指令同時相容既有的 `/serv [密碼]` 與新增的 `/serv <底/台> [密碼]`、`/serv <底> <台> [密碼]`，不破壞任何現有指令習慣或測試。
- 完整保留 `go-qkmj` 現有 RBAC（以 `RoleAdmin` 取代舊版魔術數字 `level=99`）、95p3 救濟門檻（`< 20000` 且 `>= 16` 局）與不踢負債政策。

**Non-Goals:**
- 不實作舊版 0.95p4+ 附錄 F.5 之「救濟門檻改 `< 15,000` 不限局數」與「等級 0 負債強制斷線」。
- 不實作舊版附錄 F.6 之 10/30 分鐘閒置踢線或 F.7 之管理者手動調經驗值／改金額指令（留待後續獨立提案）。
- 不修改 80×24 打牌畫布六區精確座標矩陣（底／台於大廳桌表與開／進桌訊息呈現，升等祝賀透過既有左下訊息區呈現）。

## Decisions

### 1. 純領域規則放置於 `internal/rules/vip.go`，維持 `internal/store` 零 `internal/*` 匯入

- **選擇**：在 `internal/rules/vip.go` 定義 `VIPLevel`（`VIPLevelGeneral=0` 至 `VIPLevelGold=5`，`Valid()` / `Name()` / `MinExp()` / `MaxBase()` / `MaxPerFan()`）、`VIPLevelForExp(exp int64)`、`ExpDeltaForHand(balanceDelta int64, incrementGames bool) int64`、`ServeStakesCap(exp int64, isAdmin bool) (maxBase, maxPerFan int)`、`ValidateServeStakes(exp int64, isAdmin bool, base, perFan int) error`、`JoinStakesCap(exp int64, isAdmin bool) (maxBase, maxPerFan int, unlimited bool)`、`CanJoinStakes(exp int64, isAdmin bool, base, perFan int) bool`。
- **理由**：`table`、`lobby`、`tui`、`cmd/qkmj` 全數已合法匯入 `internal/rules`，無須變更 `arch_test.go` 分層規則或引入新套件。`internal/store` 維持純持久化職責：僅接受 `SettlementEntry.ExpDelta`（驗證 `>= 0`，且和局 MUST 為 `0`），於 `SettleHand` 單一 `ExecBatch` 內執行 `exp = exp + ?`，並回傳 `[]SettlementSeatOutcome{{Username, OldExp, NewExp}}`。
- **替代方案**：在 `internal/store` 內建 VIP 等級表並讓 `lobby`/`tui` 重複定義——遭拒，會違反單一事實來源與造成等級常數漂移。

### 2. 資料庫僅儲存 `exp`（不額外存 `vip_level` 欄位）

- **選擇**：新增 `internal/store/migrations/003_vip_exp.sql`：
  ```sql
  ALTER TABLE accounts ADD COLUMN exp INTEGER NOT NULL DEFAULT 0;
  ```
- **理由**：由於本提案採「結算即時升等」且無獨立調級／降等需求，VIP 等級完全是 `exp` 的純決定性函式（`VIPLevelForExp(exp)`），消除 `exp` 與 `level` 不一致的非法狀態。同時單一 `ALTER TABLE ... ADD COLUMN ... DEFAULT 0` 對 SQLite（`modernc.org/sqlite`）與 rqlite 均完全原子且對既有資料庫無痛相容，既有帳號從 `exp = 0` 起算。

### 3. `SettleHand` 回傳 `SettlementResult` 觸發即時 `table.LevelUpEvent`

- **選擇**：
  - `store.Store.SettleHand(ctx, req) (SettlementResult, error)`（含 `Seats []SettlementAccountOutcome{Username, OldExp, NewExp}`），於載入 4 位帳號列時已取得 `OldExp`，`ExecBatch` 成功後回傳 `NewExp = OldExp + ExpDelta`，零額外資料庫查詢。
  - `table.HandSettler.SettleHand(ctx, req) (SettlementResult, error)` 同步對齊，由 `cmd/qkmj/adapter.go` 轉接。
  - `table.Table` 於 `persistSettlement` 成功後，比對每席 `rules.VIPLevelForExp(oldExp)` 與 `rules.VIPLevelForExp(newExp)`；若有升級（`newLevel > oldLevel`），向該桌廣播 `table.LevelUpEvent{Seat, Username, OldLevel, NewLevel, NewExp}`（公開祝賀且不含任何隱藏牌面資訊）。
- **替代方案**：由 `Table` 在結算後再額外呼叫 `GetAccount` 查詢經驗值——遭拒，會多出 4 次 DB 查詢且破壞單一語意原子操作邊界。

### 4. `/serv` 向下相容多語法解析與明確錯誤回報

`lobby.ParseCommand` 針對 `/serv`（`/s`、`/open`）之純函式解析規則：
- `0` 個 token（`/serv`）→ `HasCustomStakes=false`, `Password=""`（使用預設 `500/200`）
- `1` 個 token：
  - 若含 `/`（例如 `/serv 1000/500`）→ 拆分為 `base/perFan` 並嚴格解析正整數，失敗設 `InvalidStakes`；`Password=""`
  - 若不含 `/`（例如 `/serv pass123`、`/serv 1234`）→ `HasCustomStakes=false`, `Password=tok1`（100% 保留既有 `/serv [密碼]` 相容性）
- `2` 個 token：
  - 若第 1 個 token 含 `/`（`/serv 1000/500 pass123`）→ 解析 `base/perFan`，`Password=tok2`
  - 否則若第 1 與第 2 個 token 皆為可解析整數（含負數或 `0`，供邊界明確報錯，例如 `/serv 1000 500` 或 `/serv 400 200`）→ `HasCustomStakes=true`, `Base=tok1`, `PerFan=tok2`, `Password=""`
  - 否則 → `InvalidStakes`（明確提示合法用法 `/serv [底/台] [密碼]` 或 `/serv <底> <台> [密碼]`）
- `3` 個以上 token：
  - 若前兩個為整數（`/serv 1000 500 pass123`）→ `HasCustomStakes=true`, `Base=tok1`, `PerFan=tok2`, `Password=tok3`
  - 否則 → `InvalidStakes`

在 `Lobby.handleServ` 與 `Lobby.handleJoin` 執行前，以 `fetchFreshAccount(ctx, username)` 取代原本只取餘額的 `fetchAccountBalance`，同步刷新會話快取的 `Balance`、`Exp` 與 `Roles`，確保玩家剛在上一桌升等後離桌即可立即以新上限開桌或進桌。

### 5. `RoleAdmin` 與內建 AI（`/ai`）權限設計

- **`RoleAdmin`**：於 `Lobby` 透過 `slot.account.HasRole(RoleAdmin)` 傳入 `isAdmin=true` 至 `rules.ValidateServeStakes` 與 `rules.CanJoinStakes`，享有最高 `3000/1500` 開桌上限、無進桌限制與系統管理者登入問候；一般結算照常累計 `exp`。
- **內建 AI（`QKMJ0`–`QKMJ9`）**：桌長透過 `/ai` 呼叫 `Table.AddBot`，不經過玩家 `/join` 的 VIP 門檻檢查，故可加入任意底／台牌桌；胡牌結算與真人採完全相同的 `ExpDelta` 規則寫入 `accounts.exp`，`/stat QKMJ0` 同步顯示其累積經驗值與等級。

## Risks / Trade-offs

- **修改 `HandSettler.SettleHand` 簽章影響既有測試與轉接層**：
  - 緩解方式：全部呼叫端皆在單一倉庫內（`internal/store`、`internal/table`、`cmd/qkmj/adapter.go`、`internal/table/settlement_test.go`、`internal/bot/pool_test.go`），改動集中且由編譯期完全把關。
- **`/table` 與 `/free` 新增「底/台」欄可能擠壓長附註寬度**：
  - 緩解方式：大廳訊息區可用寬度為 74 欄；`桌長(10) + 人數(4) + 底/台(9, 如 3000/1500) + 間距(9)` 共佔 32 欄，仍有 42 欄供附註且既有 `renderWrappedMessages` 已支援超寬自動按字素換行，不會破版。
- **跨節點並發結算時 `OldExp` 與 `NewExp` 的瞬時競爭**：
  - 緩解方式：單一帳號同時僅能於一張牌桌進行對局，因此 `OldExp` 在該局結算期間不會被其他桌同時異動；且寫入端採 SQL 相對增量 `exp = exp + ?`，即使發生極端並發也不會遺失經驗值。
