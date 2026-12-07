# Tasks

## 1. 純領域 VIP 等級與經驗值規則（`internal/rules`）

- [x] 1.1 依 TDD 建立 `internal/rules/vip_test.go` 與 `internal/rules/vip.go`：實作六階 `VIPLevel`（一般至金卡）與常數表、`VIPLevelForExp`、`ExpDeltaForHand`（輸 `+5`、平 `+10`、贏 `+15`、和局 `+0`）、`ServeStakesCap`、`ValidateServeStakes`、`JoinStakesCap`、`CanJoinStakes`，並執行 `go test -race ./internal/rules/...` 驗證所有邊界值、負數保護、越級進桌與 `isAdmin` 規則。

## 2. 資料庫遷移與原子經驗值結算（`internal/store`）

- [x] 2.1 新增 `internal/store/migrations/003_vip_exp.sql`（`ALTER TABLE accounts ADD COLUMN exp INTEGER NOT NULL DEFAULT 0`），更新 `internal/store/types.go`（`Account.Exp`、`SettlementEntry.ExpDelta`、`SettlementAccountOutcome`、`SettlementResult`）與 `internal/store/account.go`（`accountSelectColumns` 與掃描邏輯），並於 `internal/store/account_test.go` 驗證新註冊與既有帳號預設 `Exp == 0`。
- [x] 2.2 更新 `internal/store/settlement.go` 的 `SettleHand`：驗證 `ExpDelta >= 0` 與和局須為 `0`，於單一 `ExecBatch` 累加 `exp = exp + ?` 並回傳四席 `OldExp`/`NewExp`（`SettlementResult`）；於 `internal/store/settlement_test.go` 與 `rqlite_test.go` 驗證胡牌（含 AI）、和局、負數／非零和局 `ExpDelta` 拒絕與重複 `HandID` 冪等，執行 `go test -race ./internal/store/...` 通過。

## 3. 牌桌自訂底／台與即時升等通知（`internal/table`、`internal/bot`）

- [x] 3.1 於 `internal/table/types.go`、`actor.go`、`events.go` 與 `ports.go` 新增 `WithStakes(base, perFan)`（驗證 >= `500/200`）、`Summary.Base`/`Summary.PerFan`、`LevelUpEvent` 與對齊後之 `HandSettler.SettleHand` 介面（含 `SettlementEntry.ExpDelta` 與 `SettlementResult`），並同步更新 `internal/bot/pool_test.go` 測試替身。
- [x] 3.2 更新 `internal/table/settlement.go` 以 `rules.ExpDeltaForHand` 填入 `ExpDelta`，於 `SettleHand` 落盤成功後偵測 `VIPLevelForExp(NewExp) > VIPLevelForExp(OldExp)` 立即派發 `LevelUpEvent`（結算失敗時不派發）；於 `internal/table/types_test.go` 與 `settlement_test.go` 補齊自訂底台計分、非法底台拒絕與跨門檻即時升等測試，執行 `make test-race` 通過。

## 4. 大廳指令、VIP 門檻驗證與 Composition Root 接線（`internal/lobby`、`cmd/qkmj`）

- [x] 4.1 擴充 `internal/lobby/command.go` 的 `ServCommand` 與純函式 `ParseCommand`：相容 `/serv`、`/serv <密碼>`、`/serv <底/台> [密碼]` 與 `/serv <底> <台> [密碼]`，並於 `internal/lobby/command_test.go` 覆蓋全部語法與錯誤格式。
- [x] 4.2 擴充 `internal/lobby/types.go`、`events.go`、`table_commands.go` 與 `commands.go`：`AccountInfo.Exp`、`TableListing.Base`/`PerFan`、`StatEvent` 在線／所在桌狀態、`/help` `/serv` 說明；`/serv` 與 `/join` 前呼叫 `fetchFreshAccount` 同步最新 `Balance`/`Exp`/`Roles` 並執行 `rules.ValidateServeStakes`（越界明確拒絕）與 `rules.CanJoinStakes`（`RoleAdmin` 與 `/ai` 豁免）；更新 `cmd/qkmj/adapter.go` 轉接 `Exp` 與 `SettlementResult`。於 `internal/lobby/*_test.go` 與 `cmd/qkmj/adapter_test.go` 補齊完整測試並執行 `make test-race` 通過。

## 5. TUI 呈現與即時升等祝賀（`internal/tui`）

- [x] 5.1 更新 `internal/tui/format.go` 與 `internal/tui/model.go`：登入問候依 `RoleAdmin`／VIP 等級顯示對應歡迎詞與等級／經驗值；`/table` 與 `/free` 新增「底/台」欄；`/stat` 新增「經驗值、等級、狀態」列；打牌期間處理 `table.LevelUpEvent` 於訊息區即時顯示升等祝賀與新底／台上限。於 `internal/tui/render_lobby_test.go` 與 `model_test.go` 補齊單元與事件處理測試並執行 `make test-race` 通過。

## 6. 整合品質閘門與審查

- [x] 6.1 執行 `make check`、`GOWORK=off make check` 與 `make coverage-check`（含 `cmd/qkmj/arch_test.go` 分層驗證與 >= 90% 覆蓋率），並針對完整 `git diff` 完成 5 軸程式碼審查（Correctness、Readability、Architecture、Security、Performance），解決所有阻塞問題。

## Workflow follow-up

- 實作並通過所有品質閘門後，執行 spec 同步與歸檔（`openspec archive`）。
