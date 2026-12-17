# Tasks

## 1. 純領域 VIP 與分級補血規則（`internal/rules`）

- [x] 1.1 在 `internal/rules/vip.go` 擴充 `VIPTier` 加入六階 `BaseBalance` 與 `ReliefThreshold()`，實作 `EvaluateVIPLevel(current, exp, balance)` 與 `ComputeRelief(level, balance, exp)`，將 `ExpDeltaForHand` 改為胡牌固定 `+10`（和局 `0`），並將 `ServeStakesCap`／`ValidateServeStakes`／`JoinStakesCap`／`CanJoinStakes` 簽章改以 `VIPLevel` 為輸入；補齊 `internal/rules/vip_test.go` 表驅動測試並確認 `go test -race ./internal/rules/...` 通過。

## 2. 持久化 `vip_level`、原子補血與結算升降級（`internal/store`）

- [x] 2.1 新增 `internal/store/migrations/004_vip_level.sql`（新增 `accounts.vip_level` 並回填既有帳號初始等級），於 `internal/store/types.go` 與 `account.go` 擴充 `Account.VIPLevel`、`AuthResult`（`ExpPenalty`、`OldVIPLevel`、`NewVIPLevel`）、`BotReliefResult` 與 `SettlementAccountOutcome`（`OldLevel`、`NewLevel`），並新增 `internal/store/vip.go` 實作未匯出之 0.95p4 分級補血與雙條件升降級邏輯；確認遷移與讀取測試通過。
- [x] 2.2 更新 `Authenticate`、`GrantBotRelief`、`SettleHand`、`AdminSetBalance` 與 `AdminSetExp` 於單一原子 `ExecBatch` 內套用 0.95p4 分級補血（取消 16 局補血門檻、扣 `補血量 ÷ 10` 經驗值且下限 `0`、即時檢核降級）與雙條件 `vip_level` 更新；更新並擴充 `internal/store` 單元測試確認 `go test -race ./internal/store/...` 通過。

## 3. 牌桌、大廳、TUI 與 CLI 接線整合（`internal/table`、`internal/lobby`、`internal/tui`、`cmd/qkmj`）

- [x] 3.1 更新 `internal/table`（`ports.go`、`events.go`、`settlement.go`、`actor.go`）：`LevelUpEvent` 改依 `SettleHand` 回傳之 `NewLevel > OldLevel` 判定，`BotReliefOutcome` 與 `BotReliefEvent` 附帶 `ExpPenalty`、`OldLevel`、`NewLevel`；更新 `internal/table` 測試並確認 `go test -race ./internal/table/...` 通過。
- [x] 3.2 更新 `internal/lobby`（`types.go`、`actor.go`、`table_commands.go`）：`AccountInfo` 攜帶 `VIPLevel`、`AuthOutcome` 攜帶補血與降級明細，`/serv` 與 `/join` 改依 `slot.account.VIPLevel` 檢查門檻；更新 `internal/lobby` 測試並確認 `go test -race ./internal/lobby/...` 通過。
- [x] 3.3 更新 `internal/tui`（`format.go`、`model.go`）：`FormatLoginGreeting`、`FormatStatLines` 改依持久化 `VIPLevel` 顯示等級與上限，登入補血與 `FormatBotReliefNotice` 顯示實際目標金額、扣除經驗值與降級提示；更新 `internal/tui` 測試並確認 `go test -race ./internal/tui/...` 通過。
- [x] 3.4 更新 `cmd/qkmj`（`adapter.go`、`mjrec.go`）傳遞 `VIPLevel` 與補血／升降級欄位，於 `cmd/qkmj/adapter_test.go` 新增 `store` 與 `rules` 六階常數／升降級／補血跨套件一致性測試，並更新 `cmd/qkmj` 測試確認 `go test -race ./cmd/qkmj/...` 通過。

## 4. 全倉品質驗證與整合審查

- [x] 4.1 執行完整 `make check`（`fmt-check`、`vet`、`lint`、`test-coverage`）與 `GOWORK=off make check`，確認零警告、零資料競爭且覆蓋率達標（>= 90%），並執行 5-axes `code-review-and-quality` 審查。

## Workflow follow-up

- 審查並核可後以 `/openspec-apply-change` 依 TDD 實作各項任務。
- 完成驗證與 code review 後以 `sacp` 歸檔變更並推送至 `origin/main`。
