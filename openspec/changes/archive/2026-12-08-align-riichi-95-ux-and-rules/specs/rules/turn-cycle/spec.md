# rules/turn-cycle Spec Delta

## MODIFIED Requirements

### Requirement: 立直與天聽（公平版）
未宣告聽牌且非過水（`!PassedWin`）之玩家於自身回合（可摸張數 > 0 且未處於四槓和待決狀態），無論是否已副露（含摸牌後以及吃／碰之後進入出牌前），若暗手存在打出後即構成聽牌的牌，系統 SHALL 私有提供可宣告聽牌之棄牌清單（`CanRiichi` 與 `RiichiDiscardTiles`）；判定聽牌僅看牌型（34 種牌中存在至少一張加上剩餘暗手與既有副露可組成胡牌型，且該張在自身已知牌中未達 4 張），不計剩餘牌牆張數。玩家以單一動作宣告聽牌並指定其中一張棄牌後，系統公開立直狀態（僅第一輪場上無人吃碰槓且本人未出牌時標記 `IsTianTing=true`）、立即打出該牌並鎖定其手牌：宣告聽牌後禁止吃、碰、暗槓、加槓，且後續每次摸到非花牌若未自摸 MUST 僅能打出該張剛摸進之牌；立直 MUST NOT 揭露他家暗手。

#### Scenario: 門清聽牌宣告立直後鎖定摸切且不揭露他家暗手
- **WHEN** 門清且非過水玩家於自身回合宣告立直並打出指定聽牌棄牌，下一輪摸到非胡牌五索後嘗試改打手中原本之一萬
- **THEN** 宣告立直當下公開 `RiichiDeclaredEvent` 且無任何他家暗手事件；後續嘗試改打一萬遭 `ErrRiichiLocked` 拒絕，僅允許打出剛摸進之五索

#### Scenario: 吃碰副露後聽牌亦可宣告聽牌並鎖定摸切
- **WHEN** 玩家碰牌後暗手存在打出後即構成聽牌的牌且目前非過水、可摸張數大於 0
- **THEN** 系統於碰牌完成後進入 `PhaseWaitSelfDeclare` 私有提供 `CanRiichi` 與可聽牌棄牌清單（不提供自摸、槓或九么九）；玩家宣告後公開 `RiichiDeclaredEvent`（`IsTianTing=false`）並鎖定後續摸切，胡牌時因非門清不計立直 1 台

#### Scenario: 過水狀態下不提供宣告聽牌
- **WHEN** 玩家剛放棄一次胡牌機會而處於過水狀態，輪到自己回合即使暗手存在聽牌棄牌
- **THEN** `SelfDeclarePromptEvent` 不提供 `CanRiichi`（且直接送出 `SelfDeclareRiichi` 遭拒絕）

#### Scenario: 第一輪未中斷立直標記天聽
- **WHEN** 閒家於第一輪場上無人吃碰槓時首次摸牌即宣告立直，隨後胡牌
- **THEN** 公開立直事件標記 `IsTianTing=true`，胡牌計入「天聽 8 台」且不另計立直 1 台
