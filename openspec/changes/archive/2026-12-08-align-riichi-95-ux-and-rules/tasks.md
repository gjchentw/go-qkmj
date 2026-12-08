# Tasks: 對齊 QKMJ 0.95 立直／宣告聽牌視覺、自動摸打與規則邊界

## 1. 規則引擎：吃碰後宣告聽牌、過水邊界與台型排序 (`internal/rules`)

- [x] 1.1 放寬 `FindRiichiDiscardTiles`（`internal/rules/decompose.go`）允許含吃／碰／明槓／加槓副露之聽牌判定，於 `internal/rules/decompose_test.go` 新增並更新門清、暗槓與明副露聽牌棄牌測試，執行 `make test-race` 通過
- [x] 1.2 於 `internal/rules/turn.go` 實作吃／碰後 `enterPostMeldTurn` 預先提示 `CanRiichi`、過水中禁止宣告聽牌（`!e.passedWin[seat]`）以及 D12 一般過水解除時機（下次摸或補進任一非花牌該張不自摸並隨即解除，立直相公永不解除），更新與新增 `internal/rules/turn_test.go` 及 `internal/rules/turn_95p3_test.go` 並執行 `make test-race` 通過
- [x] 1.3 於 `internal/rules/scoring.go` 實作 D13 台型清單排序（`立直`／`天聽` 排於一般台型之後、`連Ｎ拉Ｎ` 固定置於最末，且確認副露宣告不計立直 1 台），於 `internal/rules/scoring_test.go` 補齊順序與副露宣告 0 台測試，執行 `make test-race` 通過

## 2. 牌桌執行期：系統自動摸打與非阻塞節奏控制 (`internal/table`)

- [x] 2.1 新增 `ErrRiichiAutoPlay`、`DefaultAutoPlayDelay`（`250ms`）與建構期驗證之 `WithAutoPlayDelay(d time.Duration)` Functional Option（`internal/table/errors.go`、`internal/table/types.go`），於 `internal/table/actor_test.go` 補齊非法負延遲與合法設定測試，執行 `make test-race` 通過
- [x] 2.2 於 `internal/table/actor.go`、`internal/table/settlement.go` 與 `internal/table/projector.go` 實作已宣告聽牌座位之非阻塞 `autoPlayTimer` 自動摸打（自動摸牌、補花、非胡牌與放棄自摸相公後自動切牌）、抑制已宣告座位之 `DrawPromptEvent` 派送，以及拒絕手動 `ActionDraw`／`ActionDiscard` 回傳 `ErrRiichiAutoPlay`；於 `internal/table/actor_test.go` 驗證單家自動摸打、補花、自摸暫停／放棄成相公自動切牌、四家立直推進與 `Close()` 零阻塞零洩漏，執行 `make test-race` 通過

## 3. 終端渲染與輸入：六項動作列、四家立直棒與事件提示 (`internal/tui`)

- [x] 3.1 於 `internal/tui/glyphs.go` 擴充 `GlyphSet` 四家立直棒字形（Narrow UTF-8 `▂▂`/`▊ `/`▄▄`/` ▎`、Wide CJK `▂`/`▊`/`▄`/`▎`＋`isAmbiguousBoxRune`、Pure ASCII `==`/`||`）與 `Palette` 紅黑／無色樣式方法，於 `internal/tui/glyphs_test.go` 驗證三模式 2 欄寬度與 `ColorLevelNone` 零 ANSI 色碼，執行 `make test-race` 通過
- [x] 3.2 於 `internal/tui/render_seats.go` 與 `internal/tui/render_table.go` 實作四家紅色立直棒座標繪製（自家第 15 列取代 `A..P` 並於 `(15, 45)` 固定留 `A`、隱藏「摸牌」徽章；下家欄 50、對家列 2、上家欄 6）及 0.95 六項動作列（`col = 59 + 3*i` 含「聽」常態／可用反白／已宣告常駐反白三態，右下子框僅留 `6九`），同步更新並擴充 `internal/tui/render_table_test.go` 驗證三模式對齊與所有座標，執行 `make test-race` 通過
- [x] 3.3 於 `internal/tui/model.go` 與 `internal/tui/input.go` 處理 `RiichiDeclaredEvent` 公開訊息與 `PassedWinChangedEvent` 私有過水／相公訊息、鎖定已宣告聽牌期間之手動摸切輸入與游標 `(15, 45)`，並對齊六項動作列鍵位游標；於 `internal/tui/model_test.go` 與 `internal/tui/model_edge_cases_test.go` 補齊完整互動與訊息斷言，執行 `make test-race` 通過

## 4. AI 機器人協調與端到端驗證 (`internal/bot` & 全專案品質閘門)

- [x] 4.1 於 `internal/bot/state.go`、`internal/bot/bot.go` 與 `internal/bot/heuristic.go` 協調系統自動摸打（`SelfRiichi` 時不設 `awaitDraw`/`awaitDisc`、`SelfDeclarePass` 後不手動補切）且本機啟發式策略僅於門清狀態宣告立直；於 `internal/bot/state_test.go`、`internal/bot/heuristic_test.go` 與 `internal/bot/bot_test.go` 驗證與真實 `table.Table` 自動摸打整合零競態，執行 `make test-race` 通過
- [x] 4.2 執行完整端到端與架構品質閘門：`make check`、`GOWORK=off make check`、`make coverage-check`（覆蓋率 ≥ 90%），並確認 `arch_test.go` 與 `openspec validate align-riichi-95-ux-and-rules --strict` 全部通過

## Workflow follow-up

- 完成所有實作任務與五軸 `code-review-and-quality` 審查（清零 Critical / High 項目）後，執行 `openspec-archive-change` 同步 delta specs 並封存本變更。
