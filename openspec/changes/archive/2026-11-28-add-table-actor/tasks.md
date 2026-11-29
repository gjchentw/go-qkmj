# Tasks

## 1. 規則層唯讀視角快照查詢（`table/hidden-info-projection` 前置）

- [x] 1.1 以 TDD（RED -> GREEN -> REFACTOR）於 `internal/rules` 補齊唯讀 `HandSnapshotFor(seat Seat) (HandSnapshot, bool)`（串接 `TurnEngine`、`HandEngine` 與 `MatchEngine`），保存待回應之私有提示並以 `ProjectMeld` 遮罩他家暗槓牌面（僅對本人或已亮牌揭露），確保所有切片與 map 均為防禦性拷貝，撰寫單元測試覆蓋亮牌前後遮罩與拷貝隔離並通過 `make test-race`

## 2. 牌桌領域型別、錯誤、Consumer-Side Ports 與事件模型（`table/table-actor`）

- [x] 2.1 以 TDD 建立 `internal/table/errors.go`、`internal/table/types.go`、`internal/table/ports.go`、`internal/table/events.go` 與對應測試：定義零值為 `Unknown` 之強型別列舉（`TableState`、`LeaveReason`）、`PlayerIdentity`、`PlayerSession`、`TableSummary`（僅暴露 `HasPassword`）、Consumer-Side Ports（`HandSettler`、`BotFactory`、`BotHandle`、`BlockChecker`）、強型別牌桌事件（`RulesEvent`、`SeatJoinedEvent`、`SeatLeftEvent`、`ChatEvent`、`MutedChangedEvent`、`NoteChangedEvent`、`TableDissolvedEvent`、`SettlementFailedEvent`）及建構期驗證之 Functional Options，通過 `make test-race`

## 3. Single-Owner Table Actor、座位管理、自動開賽與自治（`table/table-actor`）

- [x] 3.1 以 TDD 建立 `internal/table/actor.go` 與生命週期／座位測試：實作單一擁有者 Actor goroutine（無全域單例、無 `init()`）、`NewTable` 建構與桌長入座 `Seat1`、`Join` 最小空位分配（2→3→4）與無負數門檻、湊滿 4 席自動開打、`Leave` 成員回退 `Open` 與桌長離開即 `Dissolved`、`Close()`／context 取消之優雅關機與已關桌安全拒收，並驗證零 goroutine 洩漏與 `make test-race`
- [x] 3.2 以 TDD 實作桌長低介入自治與 AI 補位（擴充 `internal/table/actor.go` 與測試）：實作 `SetMuted` 與靜音擋下 `SendChat`、`Kick`（僅桌長、禁踢自己、真人記入不分大小寫 `kickedUsers` 禁重入同桌、AI 移出不列入禁重入）、私人密碼常數時間比對、`BlockChecker` 雙向封鎖檢查（帶逾時），以及 `AddBot`／`RemoveBot`（透過 `BotFactory` 防重複帳號、僅桌長於 `Open` 補位、關桌或移出時無死鎖釋放 Bot goroutine），通過 `make test-race`

## 4. 思考計時、同步帳務結算與強跳處理（`table/table-actor`）

- [x] 4.1 以 TDD 建立 `internal/table/settlement.go` 與測試：實作注入式時鐘累計思考時間並送入 `MatchEngine.Apply`（不強制逾時出牌或 Pass）、收到 `HandSettledEvent`（含胡牌與各類和局）時以帶逾時之 context 同步呼叫 `HandSettler.SettleHand`（含唯一 `HandID`、`NodeName` 與四家真人／AI 明細）、`SettleHand` 失敗時廣播 `SettlementFailedEvent` 並安全退回 `Open` 避免帳務脫鉤，以及僅對真人中途主動離桌／斷線／慢消費者觸發 `RecordAbandonedHand`（排除 `/kick` 與 AI），通過 `make test-race`

## 5. 視角過濾投影與慢消費者非阻塞隔離（`table/hidden-info-projection`）

- [x] 5.1 以 TDD 建立 `internal/table/projector.go` 與隔離／壓測測試：實作 `AudiencePublic`/`AudiencePrivate` 嚴格路由與 `SnapshotFor(seat)` 視角安全 `PlayerView` 快照（亮牌前對桌長、成員與 AI 一律隱藏牌牆、他家暗手、他家暗槓與他家宣告選項；亮牌後揭露；防禦性拷貝隔離外部竄改），以及每位玩家固定容量有界事件佇列之非阻塞派發、慢消費者自動剔除清理與單方關閉通道防 panic 測試，通過 `make test-race`

## 6. 品質閘門、架構邊界檢查與 5 軸審查

- [x] 6.1 驗證 `internal/table` 僅依賴標準庫與 `internal/rules`（零框架依賴、零 `internal/store`／`internal/bot` 匯入、零 `init()` 與全域狀態），執行 `make check`、`make coverage-check`（覆蓋率 >= 80%）與 `GOWORK=off make check`，並完成 5 軸 `code-review-and-quality` 審查與所有 Critical/High 問題修復

## Workflow follow-up

- 使用者審查並確認後，將 `table/table-actor` 與 `table/hidden-info-projection` 同步至 `openspec/specs/` 並歸檔本變更。
- 歸檔完成後進入下一層 `internal/bot`（`bot/ai-player`）與 `internal/lobby`（`lobby/lobby-actor`、`lobby/session-commands`），並展開先前延後的 UX 討論（`/bot`、`/mute` 與私人密碼桌輸入互動）。
