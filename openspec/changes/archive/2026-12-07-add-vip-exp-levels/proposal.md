# Proposal

## Why

舊版 QKMJ 0.95p4+ 導入了廣受老玩家喜愛的「經驗值與 VIP 等級制度」（一般、錫卡、鐵卡、銅卡、銀卡、金卡），讓玩家透過累積對局獲得經驗值、解鎖更高底／台牌桌並享有專屬登入問候與進桌資格。目前 `go-qkmj` 的規則引擎已預留 `WithStakes(base, perFan)` 能力，但尚未建立經驗值累積、VIP 等級表、自訂底／台開桌與進桌等級限制。引入此套核心完整版 VIP 制度，可補齊經典 QKMJ 長期遊玩成長感，同時維持 `go-qkmj` 現代化的 RBAC 權限管理與既有經濟安全政策。

## What Changes

- **純領域 VIP 等級與經驗值規則（`internal/rules`）**：定義 0.95p4+ 六階 VIP 等級表（等級 0 一般 `0` → `500/200`、等級 1 錫卡 `5,000` → `600/300`、等級 2 鐵卡 `10,000` → `1,000/500`、等級 3 銅卡 `20,000` → `1,400/700`、等級 4 銀卡 `50,000` → `2,000/1,000`、等級 5 金卡 `100,000` → `3,000/1,500`）、每局胡牌結算經驗值增量公式（輸 `+5`、金額不變 `+10`、贏 `+15`；和局 `+0`），以及開桌／進桌底台資格判定純函式（等級 0 限本人上限、等級 1–4 可加入高一級上限桌、等級 5 與 `RoleAdmin` 無進桌限制）。
- **帳號持久化與原子結算擴充（`internal/store`）**：透過 SQL 遷移 `003_vip_exp.sql` 在 `accounts` 表新增 `exp INTEGER NOT NULL DEFAULT 0`（既有帳號從 `0` 起算）；`SettleHand` 於同一原子批次對四家（真人與 `QKMJ0`–`QKMJ9` 一視同仁）執行 `exp = exp + ?` 並回傳每席結算前後經驗值供即時升等偵測。**沿用既有 95p3 救濟門檻（`< 20000` 且 `>= 16` 局）、不導入負債強制斷線，亦不使用 `level=99` 魔術數字取代 RBAC。**
- **牌桌底／台設定與即時升等通知（`internal/table`）**：`Table` 新增 `WithStakes(base, perFan)`（預設 `500/200`，驗證不得低於 `500/200`），轉交 `rules.MatchEngine` 並揭露於 `Summary`；`SettleHand` 落盤成功後，若有玩家經驗值跨過新等級門檻，立即發出強型別 `LevelUpEvent` 祝賀，離桌後即可立即使用新上限開桌或進桌。
- **大廳 `/serv`、`/join`、`/table`、`/free` 與 `/stat` 整合（`internal/lobby`）**：
  - `/serv` 同時相容 `/serv [密碼]`、`/serv <底/台> [密碼]` 與舊版 `/serv <底> <台> [密碼]`（單一參數不含 `/` 一律視為密碼）；指定底／台低於 `500/200` 或超過本人上限（`RoleAdmin` 享 `3000/1500` 上限）時明確拒絕並提示個人等級與上限。
  - `/join` 依最新帳號經驗值與角色檢查進桌底／台資格，不符時回報明確拒絕提示；桌長呼叫 `/ai` 召喚之內建機器人不受底／台進桌限制，但結算時與真人同樣累積經驗值。
  - `/table`、`/free` 之 `TableListing` 新增 `Base`/`PerFan`；`/stat` 之 `StatEvent` 補充經驗值、在線／所在桌狀態。
- **TUI 顯示與祝賀訊息（`internal/tui`）**：登入問候依等級／`RoleAdmin` 顯示對應歡迎詞與等級／經驗值；`/table` 與 `/free` 新增「底/台」欄；`/stat` 新增「經驗值、等級、狀態」列；局末收到 `table.LevelUpEvent` 時於訊息區即時顯示升等祝賀與新底／台上限。

## Capabilities

### New Capabilities

- `rules/vip-progression`: 定義 QKMJ 0.95p4+ 純函式 VIP 等級表（一般至金卡）、胡牌經驗值增量計算，以及開桌與進桌底／台資格判定規則。

### Modified Capabilities

- `store/account-economy`: 帳號新增 `exp` 持久化欄位（既有帳號預設 `0`），`SettleHand` 原子批次累加四家經驗值並回傳各席結算前後經驗值；維持既有 95p3 救濟、不踢負債與 RBAC 契約。
- `table/table-actor`: 支援每桌自訂底／台（`WithStakes` 與 `Summary` 揭露），以及局末同步結算落盤後之即時 `LevelUpEvent` 派發。
- `lobby/session-commands`: 擴充 `/serv` 相容底／台與密碼語法及越界拒絕、`/join` VIP 等級門檻檢查（`RoleAdmin` 與 `/ai` 豁免）、開／進桌底台回報，以及 `/table`、`/free`、`/stat`、`/help` 欄位擴充。
- `tui/table-canvas`: 大廳登入問候（含一般提示、VIP 歡迎詞、管理者歡迎詞）、`/table` 與 `/free`「底/台」欄、`/stat` 經驗值／等級／狀態列，以及打牌區即時升等祝賀訊息呈現。

## Impact

- **影響套件**：`internal/rules`、`internal/store`（含 `migrations/003_vip_exp.sql`）、`internal/table`、`internal/lobby`、`internal/tui`、`cmd/qkmj`（`storeAdapter` 接線）與 `internal/bot`（僅測試 fake `HandSettler` 簽章對齊）。
- **架構不變量**：嚴格維持 [`cmd/qkmj/arch_test.go`](file:///home/antigravity/gjchentw/go-qkmj/cmd/qkmj/arch_test.go) 單向依賴邊界——VIP 等級規則集中於 `internal/rules`，`internal/store` 維持零 `internal/*` 匯入，SQLite 與 rqlite 皆使用相容之單純 `ALTER TABLE ... ADD COLUMN` 遷移與 `ExecBatch` 原子更新。
- **向下相容性**：既有 `/serv [密碼]` 與無參數 `/serv` 行為 100% 保留；既有資料庫自動遷移不遺失資料；既有關於 95p3 救濟、排名與 RBAC 管理指令之規格不受破壞。
