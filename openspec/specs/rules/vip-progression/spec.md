# rules/vip-progression Specification

## Purpose

定義 QKMJ 0.95p4+ 經驗值與 VIP 等級制度之純領域規則：涵蓋六階 VIP 等級表（一般至金卡）與單一來源即時等級推導、胡牌結算經驗值增量公式，以及開桌／進桌底台上下限與管理者資格判定純函式。

## Requirements

### Requirement: QKMJ 0.95p4+ 六階 VIP 等級表與即時等級推導
系統 SHALL 在 `internal/rules` 以純函式維護 QKMJ 0.95p4 六階 VIP 等級表（零全域可變狀態、零 I/O），含所需經驗值、基本金額、補血門檻（`基本金額 − 5000`）與底／台上限：一般（`0`／`20000`／`500/200`）、錫卡（`5000`／`30000`／`600/300`）、鐵卡（`10000`／`50000`／`1000/500`）、銅卡（`20000`／`100000`／`1400/700`）、銀卡（`50000`／`250000`／`2000/1000`）、金卡（`100000`／`500000`／`3000/1500`）。並提供 `EvaluateVIPLevel(current VIPLevel, exp, balance int64) VIPLevel`：經驗值與餘額皆達更高階門檻時升級；僅於經驗值低於當前等級門檻時降級至 `VIPLevelForExp(exp)`；單純餘額減少不降級。

#### Scenario: 依累計經驗值即時推導六階 VIP 等級與上限
- **WHEN** 分別傳入經驗值 `-10`、`0`、`4999`、`5000`、`10000`、`20000`、`50000`、`100000`、`250000` 呼叫 `VIPLevelForExp`
- **THEN** 依序回傳「一般（0）」「一般（0）」「一般（0）」「錫卡（1）」「鐵卡（2）」「銅卡（3）」「銀卡（4）」「金卡（5）」「金卡（5）」，且各階對應之基本金額與底／台上限與 0.95p4 等級表完全一致

#### Scenario: 雙條件升級與經驗值不足始降級之滯後行為
- **WHEN** 以 `current=一般` 測試 `(exp=5000, balance=25000)` 與 `(exp=5000, balance=30000)`；另以 `current=鐵卡` 測試 `(exp=10000, balance=10000)` 與 `(exp=9500, balance=50000)` 呼叫 `EvaluateVIPLevel`
- **THEN** `(5000, 25000)` 維持一般、`(5000, 30000)` 升為錫卡；鐵卡在 `(10000, 10000)` 僅缺餘額時維持鐵卡，而在 `(9500, 50000)` 經驗不足時降為錫卡

### Requirement: 胡牌結算經驗值增量規則
每局結算時，系統 SHALL 以純函式 `ExpDeltaForHand(balanceDelta int64, incrementGames bool) int64` 計算各席經驗值增量：和局（`incrementGames == false`）一律回傳 `0`；胡牌結算（`incrementGames == true`）對齊 QKMJ 0.95p4 原版公式，四家無論輸贏或平盤一律回傳固定 `+10`（`ExpPerHand`）。

#### Scenario: 胡牌三種損益結果與和局之經驗值增量
- **WHEN** 某局放槍胡結算四家損益分別為 `+1100`、`-1100`、`0`、`0`（`incrementGames=true`），另有一局海底流局（`incrementGames=false`）
- **THEN** 胡牌結算四家經驗值增量一律為 `+10`、`+10`、`+10`、`+10`；流局四家經驗值增量皆為 `0`

### Requirement: 開桌與進桌底／台資格判定規則
系統 SHALL 提供以持久化 `VIPLevel` 為輸入之純函式驗證開桌與進桌之底／台資格：
- **開桌資格（`ValidateServeStakes`）**：所有開桌底／台皆 MUST 至少為 `500/200`；一般與 VIP 玩家之底／台 MUST 不超過自身 `VIPLevel` 上限；具 `RoleAdmin`（`isAdmin=true`）者享最高上限 `3,000/1,500`。
- **進桌資格（`CanJoinStakes`）**：等級 0（一般）僅能加入 `500/200` 牌桌；等級 1 至 4（錫卡至銀卡）可加入不超過「高一級」上限之牌桌；等級 5（金卡）與 `isAdmin=true` 無進桌底／台限制。

#### Scenario: 等級 0 不可越級、等級 1 至 4 可越一級、金卡與管理者無限制
- **WHEN** 以不同 `VIPLevel` 與 `isAdmin` 旗標測試加入 `500/200`、`600/300`、`1000/500`、`1400/700`、`3000/1500` 牌桌
- **THEN** 等級 0 僅可加入 `500/200`（無法加入 `600/300`）；錫卡（等級 1）可加入 `1000/500` 但不可加入 `1400/700`；銀卡（等級 4）、金卡（等級 5）與管理者皆可加入 `3000/1500`

### Requirement: QKMJ 0.95p4 分級補血與經驗扣除純函式
系統 SHALL 在 `internal/rules` 提供純函式 `ComputeRelief(level VIPLevel, balance, exp int64) ReliefCalc`：當 `balance < level.ReliefThreshold()`（即該等級 `BaseBalance - 5000`）時，將金額補回 `level.BaseBalance()`、計算扣除經驗值 `expPenalty = (level.BaseBalance() - balance) / 10`、計算新經驗值 `newExp = max(0, exp - expPenalty)`，並以 `EvaluateVIPLevel(level, newExp, level.BaseBalance())` 立即檢核降級；若未低於門檻則回傳 `Granted=false` 且維持原值。

#### Scenario: 高階玩家低於基本金額減五千時觸發分級補血並扣經驗值與檢核降級
- **WHEN** 鐵卡玩家（`level=2`，基本金額 `50000`，門檻 `45000`，所需經驗 `10000`）餘額為 `40000`、經驗值為 `10200` 呼叫 `ComputeRelief`
- **THEN** 回傳 `Granted=true`、`NewBalance=50000`、`ReliefAmount=10000`、`ExpPenalty=1000`、`NewExp=9200` 且立即降級為 `NewLevel=錫卡（1）`

#### Scenario: 餘額未低於門檻或經驗值扣抵歸零邊界
- **WHEN** 一般玩家餘額 `15000`（等於門檻 `15000`）呼叫 `ComputeRelief`；另一般玩家餘額 `-5000`、經驗值 `100` 呼叫 `ComputeRelief`
- **THEN** 前者回傳 `Granted=false`；後者回傳 `Granted=true`、`NewBalance=20000`、`ExpPenalty=2500`、`NewExp=0`（不為負數）、`NewLevel=一般（0）`
