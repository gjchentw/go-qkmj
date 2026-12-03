# table/table-actor Spec Delta

## MODIFIED Requirements

### Requirement: 思考時間累計與局末同步帳務結算
系統 SHALL 透過注入之時鐘累計各家思考時間並傳入 `MatchEngine.Apply`，不強制出牌或宣告逾時。每局開打時 Table Actor MUST 產生並快取該局專屬之全域唯一 `HandID`（預設包含時間有序加密隨機 UUID，且可透過 `WithHandIDGenerator` 注入以利測試），確保跨重啟、跨節點與同桌多局皆不碰撞，同時同局重試維持相同 `HandID` 以保留冪等性。當 `MatchEngine` 產生 `HandSettledEvent` 時，Table Actor SHALL 同步呼叫 `HandSettler.SettleHand`，成功落盤後才廣播結算；若結算失敗，MUST 以注入之結構化記錄器記錄低基數錯誤日誌、廣播結算失敗事件並中止本場退回 `Open`。

#### Scenario: 胡牌與和局皆同步落盤後才進入局間準備
- **WHEN** 一局以胡牌或流局結束並產生 `HandSettledEvent`
- **THEN** Table Actor 以唯一 `HandID` 與 `NodeName` 同步呼叫 `HandSettler.SettleHand` 完成四家（含 AI）帳務寫入，成功後才向四家投遞結算與等待確認事件

#### Scenario: 結算寫入失敗時安全中止本場避免帳務脫鉤
- **WHEN** 一局結束呼叫 `HandSettler.SettleHand` 時底層回傳逾時或資料庫錯誤
- **THEN** Table Actor 以結構化日誌記錄該次失敗（含 `table_id`、`hand_id`、`node_name` 與 `error`）、向全桌廣播結算錯誤通知並中止本場退回 `Open`，不允許以未落盤餘額直接推進下一局

#### Scenario: 同名節點重啟或重用 TableID 皆產出不重複之全域唯一 HandID
- **WHEN** 兩個獨立建立之 `Table` 使用相同 `tableID` 與 `nodeName`（模擬固定節點名重啟後重用桌號）先後完成第 1 局並寫入同一個持久化儲存層
- **THEN** 兩次結算產出之 `HandID` 互不相同，皆成功原子落盤而不觸發重複結算錯誤
