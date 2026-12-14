## MODIFIED Requirements

### Requirement: 注入式累計思考時間
系統 SHALL 維護各家本局累計思考時間（每局開始歸零），於自身宣告（`WaitSelfDeclare`）與出牌（`WaitDiscard`）動作傳入由外部計算之思考耗時後累加至行動座位（並隨出牌事件及快照公開）；摸牌（`WaitDraw`）與他家宣告視窗（`WaitClaims`／`WaitChowChoice`）不累加思考時間；規則引擎內部 MUST NOT 讀取系統時鐘。

#### Scenario: 出牌累加並公開思考時間
- **WHEN** 2 號座位本局已累計 5 秒，本次出牌傳入思考耗時 12 秒
- **THEN** 2 號座位公開的累計思考時間更新為 17 秒，規則引擎本身未存取系統時間

#### Scenario: 摸牌後自身宣告與出牌分段累加思考時間
- **WHEN** 1 號座位在 `WaitSelfDeclare` 思考 4 秒後選擇「過」（`SelfDeclarePass`），再於 `WaitDiscard` 思考 3 秒後出牌
- **THEN** 1 號座位於 `SelfDeclarePass` 後快照累計為 4 秒，出牌事件與快照最終累計為 7 秒

#### Scenario: 自身宣告暗槓或加槓仍保留思考時間
- **WHEN** 1 號座位在 `WaitSelfDeclare` 思考 5 秒後宣告暗槓或加槓
- **THEN** 1 號座位累計思考時間增加 5 秒，後續進入等待補牌或搶槓視窗時不再增加

#### Scenario: 等待摸牌與他家宣告視窗不累加思考時間
- **WHEN** 在 `WaitDraw` 傳入 6 秒摸牌，或於 `WaitClaims` 傳入 8 秒吃／碰／過
- **THEN** 所有座位之累計思考時間皆不增加
