# rules/match-progression Spec Delta

## MODIFIED Requirements

### Requirement: 打完四圈統計資料（0.95p）
系統 SHALL 在每一將（東、南、西、北四圈）內累計各座位的輸贏金額、放槍次數、胡牌次數（放槍胡／搶槓／七搶一，不含自摸）、自摸次數（自摸／八仙過海）、已結算局數、和局次數與累計耗時（和局不累計金額與次數）。當北風圈 4 號座位做莊且由閒家胡牌（圈風將由北繞回東）時，系統 SHALL 於 `HandSettledEvent` 之後、`WaitReadyEvent` 之前立即公開 `RoundCycleCompletedEvent`（四家內容完全相同），並待全員確認 `ActionReady` 開始下一將東風圈時歸零；牌局中途或等待確認期間因有人離開而中止時，MUST 捨棄統計不公布亦不保留。

#### Scenario: 打完北風圈回東風圈輸出四圈統計並歸零續打
- **WHEN** 一場牌局打完東、南、西、北四圈，於北風圈 4 號做莊由閒家胡牌，隨後全員送出 `ActionReady` 並於第 2 將第 1 局有人自摸
- **THEN** 系統在該局 `HandSettledEvent` 之後、`WaitReadyEvent` 之前公開發出 `RoundCycleCompletedEvent`（四家金額加總為 0）；全員確認後歸零進入第 2 將東風圈 1 號位連莊 0，第 2 將統計只反映新一將的局數

#### Scenario: 北風圈末莊連莊或他圈換圈皆不公布四圈統計
- **WHEN** 北風圈 4 號做莊由莊家胡牌或和局（連莊加一），或東風圈 4 號做莊由閒家胡牌換入南風圈
- **THEN** 系統皆不發出 `RoundCycleCompletedEvent`，繼續累計同一將統計

#### Scenario: 牌局中途或等待確認期間有人離桌中止不保留統計
- **WHEN** 牌局打到西風圈或剛公布四圈統計等待全員確認時有人離桌，之後再次湊滿 4 人開賽
- **THEN** 未打完的一將不公布統計，重新開賽後第 1 將從零開始累計，不計入中止前數據
