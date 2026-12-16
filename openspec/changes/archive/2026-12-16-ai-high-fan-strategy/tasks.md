# Tasks

## 1. 本機台數與大牌潛力特徵模組（TDD）

- [x] 1.1 [RED] 新增 `internal/bot/fan_features_test.go`，以表格驅動測試涵蓋：
  - `EvaluateTenpaiFan` 複用 `rules.Score` 精確計算聽牌最低／最高台與代表台型（含混一色、清一色、碰碰胡、門清自摸、正花、莊家連莊、一般立直 `+1`、首輪天聽 `+8`）；
  - `EvaluateHandPotential` 在建構期正確辨識清一色（8 台）、混一色（4 台）、碰碰胡（4 台）、三暗刻（2 台）、小／大三元（4／8 台）、役牌刻子、一條龍／三色／平胡／斷么，且不對普通散牌誤判 `IsBigHand`；
  - 部分零值 `BoardView` 安全容錯不 panic、不依賴任何隱藏牌牆資訊；
  - 確認新測試失敗。
- [x] 1.2 [GREEN] 新增 `internal/bot/fan_features.go` 實作 `FanEstimate`、`EvaluateTenpaiFan`、`EvaluateHandPotential`、`isFirstRoundUnbroken`、`isEarlyMidGame` 與精簡中文提示格式化；執行 `make test-race` 確認綠燈。

## 2. 串接本機提示、Decision 2 指示與啟發式策略（TDD）

- [x] 2.1 [RED] 更新 `internal/bot/heuristic_test.go` 與 `internal/bot/google_test.go`，新增均衡積極高台局面測試：
  - 早中巡為保留清一色／混一色大牌容忍 `+1` 向聽不拆主色，且絕不容忍 `+2` 向聽、尾盤回歸速度優先；
  - 不盲目棄掉役牌對子／刻子；
  - 他家立直時，己方遠向聽低台優先安全現物轉守，己方高台聽牌敢對攻；
  - 早中巡門清拒吃無台屁胡與無役普通碰，但果斷碰役牌、吃碰推進混／清一色或直接聽牌；
  - 首輪天聽（`天聽+8台`）果斷報聽；一般中盤 `riichi_*` 提示含 `報聽+1台(鎖手牌)` 與精確台數，窄聽低台保留不報聽彈性；
  - `claim_pass` 提示以 `現狀向聽<N>` 為核心且絕不含「保持門清」；
  - `TestDecisionInstructions_LiteralContract` 驗證有提示／無提示版 `Instructions` 與本機輸出字面契約一致；
  - 確認新測試失敗。
- [x] 2.2 [GREEN] 更新 `internal/bot/features.go`（`DiscardFeature.Fan` 與 `FormatHint()`）、`internal/bot/heuristic.go`（`scoreDiscardFeature`、`evaluateClaimGain`、`bestRiichiDiscardOption`、`BuildDiscardRequest`、`BuildClaimRequest`）與 `internal/bot/google.go`（更新 `decisionInstructionsWithHints`／`decisionInstructionsWithoutHints`）；執行 `make test-race` 確認綠燈。
- [x] 2.3 [REFACTOR] 整理新增與修改函式，確認圈複雜度符合 linter 門檻、`use-modern-go` 風格與效能無明顯退化（跑 `go test -bench=. ./internal/bot` 觀察耗時），再跑 `make test-race`。

## 3. Pre-Archive 品質閘門與收尾

- [x] 3.1 執行 `make check` 與 `GOWORK=off make check`，確認 `fmt-check`、`vet`、`lint` 與覆蓋率（>= 90%）全數通過，且 `go.mod` 無 `replace` 指令。
- [x] 3.2 對完整 `git diff` 執行 `code-review-and-quality` 五軸審查並解決所有 Critical／High 問題。
- [x] 3.3 封存 `ai-high-fan-strategy`（同步更新 `openspec/specs/bot/ai-player/spec.md`）、提交並推送。
