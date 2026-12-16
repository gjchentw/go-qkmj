## Context

`go-qkmj` 已在 `upgrade-ai-decision-model-v2` 將預設決策模型升級至 `gemini-decision-2` 並補齊完整公開捨牌與他家副露。但實際對局中 AI 仍偏保守低台，原因在於：
1. `internal/bot/features.go` 的 `DiscardFeature` 僅計算 `ShantenAfter`、`Ukeire`、`DangerScore`；
2. `internal/bot/google.go` 的 `decisionInstructionsWithHints` 強制「向聽最低永遠第一」，不允許為高台大牌容忍向聽差，亦未區分門清與鳴牌台數差異；
3. `internal/bot/heuristic.go` 的 `scoreDiscardFeature`、`evaluateClaimGain`、`bestRiichiDiscardOption` 均未考量台數潛力（且 `tile.IsHonor() -> +15` 甚至鼓勵切掉役牌）。

`internal/rules/scoring.go` 已匯出無狀態純函式 `rules.Score(ScoreContext)`，可於不接觸任何隱藏資訊的前提下精確算台。

## Goals / Non-Goals

**Goals**
- 全體 `QKMJ0`–`QKMJ9` 統一導入「均衡積極高台策略」，提升大牌企圖心與實戰觀賞性，同時維持合理胡牌率與防守紀律。
- 透過純 Go 本機精確聽牌算台＋建構期大牌潛力評估，將高訊號台數特徵同時餵給 `gemini-decision-2`（透過選項 Hint 與改寫後的 `Instructions`）與 `HeuristicPolicy`（確保降級時棋風一致）。
- 不新增公開介面破壞性變更，維持微秒級計算效能（不拖慢 `TestTUI_EndToEndFullHandThroughRealLobbyAndTable` 與基準測試）。

**Non-Goals**
- 不依角色 `Persona` 分流不同打牌風格（已於 grill 確認全體統一策略）。
- 不將 Decision 2 單題 `choice` 拆成多題，也不更動預設 `minConfidence = 0.0`。
- 不改動 `CanSelfWin`／`ClaimWin` 的必胡快速路徑（不冒過水／相公風險）。
- 不在 CI 測試中呼叫真實外部 Gemini API。

## Decisions

### 1. 獨立純 Go 模組 `internal/bot/fan_features.go`
將台數與大牌潛力計算集中於獨立新檔案，避免膨脹既有 `features.go` 與 `heuristic.go`：

- **型別 `FanEstimate`**：
  ```go
  type FanEstimate struct {
      MinFan      int      // 聽牌時為真實最低胡牌台（含門清／花／連莊）；建構期為 0
      MaxFan      int      // 聽牌時為真實最高胡牌台（含自摸）；建構期為預估潛力台數
      Potential   int      // 統一排序用台數潛力分（供啟發式加權）
      Labels      []string // 最多 2 個精簡中文標籤（如 "清一色", "混一色", "碰碰胡", "三暗刻", "小三元", "役牌", "門清自摸", "平胡", "一條龍", "三色", "斷么", "天聽"）
      IsBigHand   bool     // 是否具 4+ 台大牌路線（清／混一色、碰碰胡、三暗刻、小大三元、小大四喜、全帶／老頭）
  }
  ```
- **聽牌精確算台 `EvaluateTenpaiFan(view BoardView, concealed16 []rules.Tile, declareRiichi bool) FanEstimate`**：
  - 找出所有讓 `concealed16 + w` 可胡且可見剩餘張數 `4 - VisibleCounts[w] > 0` 的聽張 `w`（若全數耗盡則退回全部理論聽張以免顯示 0）。
  - 呼叫 `rules.Score` 分別評估 `WinDiscard`（最低台）與 `WinSelfDraw`（最高台），帶入 `view.OwnMelds`、`view.OwnFlowers`、`view.RoundWind`、`view.SeatWind`、`view.Dealer`、`view.DealerStreak`、`IsRiichi` 與 `IsTianTing`（由 `isFirstRoundUnbroken(view)` 純計算得出，無須擴充 `BoardView` 欄位；零值欄位補安全預設以免部分測試 fixture 報錯）。
  - 萃取最具代表性的前 2 個非基礎台型名稱（若無花色／字牌台且門清則顯示 `門清自摸` 或 `平胡`）。
- **建構期大牌潛力 `EvaluateHandPotential(view BoardView, concealed []rules.Tile, melds []rules.PublicMeld) FanEstimate`**：
  - 掃描 `concealed`＋`melds` 的花色分佈、刻子／暗刻／對子數、三元與風牌（含圈門風）、順子結構（一條龍／三色／平胡無花／斷么），僅在路線距離現實可達（例如單一主花色＋字牌達 ≥11 張才算混一色潛力、純單色達 ≥11 張且無他色副露才算清一色潛力；刻子＋對子數 ≥5 且無吃牌才算碰碰胡潛力；暗刻 ≥2 才算三暗刻潛力；三元刻＋對 ≥2 組才算三元潛力）時標記 `IsBigHand` 與對應潛力台數，避免胡亂把散牌誤判為大牌。
  - **早中巡門檻定義**：`isEarlyMidGame(view)` 定義為 `view.DrawableRemaining == 0 || view.DrawableRemaining > 24`（註：`DrawableRemaining == 0` 僅在最小單元測試未填寫剩餘張數時視為預設非尾盤；真實對局最後 24 張約為尾盤 6 巡，此時自動收斂回牌效與聽牌優先）。

### 2. `DiscardFeature` 與各選項 Hint 格式
- `DiscardFeature` 新增 `Fan FanEstimate`。
- `FormatHint()` 維持既有字面契約（`聽牌`、`向聽N`、`有效進張N張`、`安全高`/`安全中`/`危險高`），並於有台數資訊時附註：
  - 聽牌：`聽牌, 有效進張8張, 預估4-7台(混一色/門清自摸), 安全中`
  - 報聽（`riichi_*`）：附加 `天聽+8台`（首輪未中斷）或 `報聽+1台(鎖手牌)`
  - 建構期具顯著潛力：`向聽2, 有效進張16張, 潛力清一色8台, 安全高`
- `BuildClaimRequest`：
  - `claim_pong` / `claim_chow_*` / `claim_kong` 附帶鳴牌後之台型／大牌潛力（如 `碰牌後向聽2→1, 役牌+1台` 或 `吃牌後向聽2→1, 潛力混一色4台`）；
  - `claim_pass` 維持 `現狀向聽<N>` 為核心，若具大牌潛力則附註實際路線（如 `現狀向聽1, 潛力清一色8台`），**絕不出現誤導性「保持門清」字樣**（尤其已有副露時）。

### 3. Decision 2 `Instructions` 更新（`internal/bot/google.go`）
更新 `decisionInstructionsWithHints` 與 `decisionInstructionsWithoutHints`（同步更新 `TestDecisionInstructions_LiteralContract` 鎖定所有引用的中文字面）：
- 明確告知模型目標為「均衡積極追求高台數的台灣 16 張麻將策略」：
  1. **優先順序**：
     - 首輪可 `天聽+8台` 強烈優先報聽；
     - 聽牌時優先選擇「預期台數高且有效進張充足」的聽法（`預估...台`），一般 `報聽+1台(鎖手牌)` 在進張寬且無明顯大牌升級時優先，聽張極窄或可改高台時可保留彈性；
     - 建構期通常以向聽數最低與有效進張較多為主，但若某選項具 `潛力` 高台大牌（4+ 台如清一色／混一色／碰碰胡／三暗刻／小大三元）且剩餘張數充足，**允許接受多 1 向聽（+1 shanten）以保留大牌路線**；
  2. **鳴牌紀律**：自身副露為 0（門清）時，不為無台屁胡吃碰破門清；但若吃／碰能直接聽牌、成就役牌刻子或推進高台大牌（`潛力`／`役牌`），應果斷鳴牌；
  3. **他家立直攻守**：僅當輸入含 `有他家已宣告立直` 時啟用防守判斷——己方已聽牌或具高台好形可對攻，遠向聽低台散牌則優先打安全牌棄和。

### 4. `HeuristicPolicy` 同步強化（`internal/bot/heuristic.go`）
- **棄牌評分 `scoreDiscardFeature(view, feat)`**：
  - 基準：`-feat.ShantenAfter * 10000 + feat.Ukeire * 120 + fanBonus - dangerPenalty`；
  - 當 `feat.ShantenAfter == 0`：依真實預期台數 `feat.Fan.Potential` 給顯著加權（每台約 `+800`，使高台聽牌在同為聽牌時能勝過多幾張進張的 0 台屁胡）；
  - 當 `feat.ShantenAfter >= 1` 且 `isEarlyMidGame(view)` 且 `feat.Fan.IsBigHand`：給予足額大牌路線加權（例如 8 台級清一色／大三元約 `+12500`、4 台級混一色／碰碰胡約 `+11000`，剛好允許在早中巡容忍最多 `+1` 向聽差，但絕不容忍 `+2` 向聽差！）；非大牌潛力（1–3 台如役牌／平胡／斷么／門清）給予 `+400 ~ +1800` 加權，用於同向聽打破平手而不盲目退向聽。
  - **修正字牌棄牌偏誤**：原 `tile.IsHonor() -> +15` 改為僅對「非役牌且孤張」加分；若為役牌（中／發／白／圈風／門風）且手牌持有 ≥2 張（對子或刻子），不加棄牌分反而小幅保護（避免輕易拆掉役牌對子）。
  - **他家立直攻守權衡**：當 `hasOpponentRiichi(view)` 時，若己方已聽牌（`ShantenAfter == 0`）或為高台好形（`ShantenAfter <= 1 && feat.Fan.IsBigHand`），維持低危險懲罰敢對攻；若為遠向聽低台（`ShantenAfter >= 2 && !feat.Fan.IsBigHand`），大幅提高危險懲罰與現物加分，優先安全牌轉守。
- **鳴牌評分 `evaluateClaimGain`**：
  - 門清狀態且 `isEarlyMidGame(view)`：
    - 若吃牌後仍未聽牌（`nextShanten > 0`）且未推進大牌（`!afterFan.IsBigHand`）且未形成一條龍／三色等明確台型 → 回傳 `0`（不為 0 台屁胡破門清！）；
    - 若碰牌對象非役牌、碰後未聽牌且未推進大牌（如碰碰胡／混清一色／小大三元） → 回傳 `0`；
    - 反之，碰役牌（1–2 台）、吃碰直接聽牌（`nextShanten == 0`）、或吃碰推進 4+ 台大牌（且向聽不惡化或下降） → 給予明確正分鼓勵鳴牌！
  - 已副露（非門清）或尾盤（`DrawableRemaining <= 24`）：回歸牌效＋台數加權，積極推進聽牌。
- **報聽決策 `bestRiichiDiscardOption`**：
  - 首輪未中斷（天聽 +8 台）：只要可報聽且 `ukeire >= 1` 立刻報聽！
  - 一般門清聽牌：比較 `riichi` 選項（帶 +1 台）與不報聽最佳棄牌——若 `ukeire >= 4`（或 `ukeire >= 3 && maxFan >= 4`）且不存在「不報聽但多 1 張同向聽高台升級」的壓倒性優勢時果斷報聽；若 `ukeire <= 2`（過窄單騎低台）則傾向暫不報聽保留換牌彈性。

## Risks / Trade-offs

- [聽牌算台效能] → 僅在 `ShantenAfter == 0` 時才呼叫 `rules.Score`，且對同一張候選棄牌只掃描實際有效聽張（通常 1–4 種牌，每種跑一次 `Decompose`+`Score` 約數微秒），對單次決策延遲影響小於 1ms；我們將以現有 benchmark 驗證。
- [早中巡大牌加權過頭導致卡在向聽 2] → 嚴格將大牌潛力加權上限控制在 `10000 < bonus < 16000`（只容忍 `+1` 向聽、絕不容忍 `+2` 向聽），且限定主花色／刻子門檻夠高且 `DrawableRemaining > 24`（尾盤自動回歸速度優先）。
- [既有測試相容性] → 逐一檢查 `internal/bot/heuristic_test.go` 與 `internal/bot/google_test.go` 既有斷言，將 `TestBuildClaimRequest_ClaimPassHintNeutral` 與 `TestDecisionInstructions_LiteralContract` 同步對齊新規格，確保不破壞任何隱藏資訊或合法性不變量。
