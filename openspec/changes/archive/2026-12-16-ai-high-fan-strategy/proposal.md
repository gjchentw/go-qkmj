## Why

現行 `go-qkmj` AI 玩家打牌偏保守、幾乎只求低台速和，根本原因在於決策鏈完全缺乏台數訊號：
1. `DiscardFeature` 僅計算向聽、進張與危險度，未評估任何台數潛力；`decisionInstructionsWithHints` 亦寫死「向聽最低優先」，導致 AI 常拆掉清一色／混一色／碰碰胡／三暗刻去胡 0 台屁胡。
2. 鳴牌與 `HeuristicPolicy` 只要能降向聽便鼓勵吃碰，在早中巡毀掉門清自摸（3 台）、立直（1 台）、平胡（2 台）與門清全額台型，且 `scoreDiscardFeature` 無差別對字牌加棄牌分，連役牌對子／刻子亦易被切出。
3. 報聽（`riichi_*`）與一般出牌的提示完全相同，無法權衡天聽（+8 台）、立直（+1 台但鎖手牌）與保留改大牌空間。

配合已升級之 `gemini-decision-2`（強化多步驟推理與中文評分），本提案為全體 `QKMJ0`–`QKMJ9` 導入統一的「均衡積極高台策略」。

## What Changes

- **本機台數與大牌潛力特徵（`internal/bot/fan_features.go`、`internal/bot/features.go`）**：
  - 聽牌（`ShantenAfter == 0`）直接複用 `rules.Score` 精確計算可見剩餘聽張的預期台數區間與代表台型（含正花、莊家連莊、門清自摸、立直與首輪天聽）。
  - 建構期（`ShantenAfter >= 1`）計算台灣 16 張麻將高台潛力（清一色 8、混一色 4、碰碰胡 4、三／四／五暗刻 2／6／8、小／大三元 4／8、小／大四喜 8／16、役牌刻子 1–2、一條龍／三色／平胡／斷么與門清潛力），並寫入棄牌、報聽、鳴牌與過牌之本機提示。
- **Decision 2 均衡積極高台指示（`internal/bot/google.go`）**：
  - 更新有提示／無提示版 `Instructions`：早中巡為 4+ 台大牌路線允許容忍 +1 向聽差；門清不為無台屁胡亂吃碰，為役牌／大牌／直接聽牌果斷鳴牌；首輪可天聽（+8 台）強烈優先報聽，一般報聽權衡 +1 台與改牌彈性；他家立直時己方已聽牌或握有大牌敢對攻、小牌遠向聽轉守。
- **同步強化 `HeuristicPolicy` 備援與鳴牌／報聽評分（`internal/bot/heuristic.go`）**：
  - 棄牌評分納入台數與大牌潛力權重，早中巡為 4+ 台大牌可容忍 +1 向聽，且不再盲目加分棄掉役牌對子／刻子。
  - 鳴牌評分保護門清（早中巡不為無台雞胡亂吃碰），但對役牌碰、混／清一色、碰碰胡、小大三元與直接聽牌給予明確加權。
  - 報聽決策區分首輪天聽（+8 台必報）與一般立直（聽張寬且無明顯大牌升級空間才報聽）。
- **完整離線局面集測試（`internal/bot/*_test.go`）**：
  - 鎖定高台棄牌、門清保護 vs 役牌／大牌鳴牌、天聽必報 vs 中盤改大牌、他家立直攻守對照與 `Instructions` 字面契約。

## Capabilities

### New Capabilities
（無）

### Modified Capabilities
- `bot/ai-player`：更新本機特徵提示與 Decision API 指示規格，並新增均衡積極高台棄牌、門清與鳴牌紀律、天聽與立直權衡之需求。

## Impact

- 受影響檔案：
  - 新增 `internal/bot/fan_features.go`、`internal/bot/fan_features_test.go`
  - 修改 `internal/bot/features.go`、`internal/bot/heuristic.go`、`internal/bot/heuristic_test.go`、`internal/bot/google.go`、`internal/bot/google_test.go`
- 不變更 `BoardView`／`Persona`／`DecisionPolicy` 公開介面簽章，維持零新增外部相依、`internal/bot` 單向分層與 `CanSelfWin`／`ClaimWin` 必胡快速路徑不變。
