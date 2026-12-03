# lobby/lobby-actor Spec Delta

## MODIFIED Requirements

### Requirement: 節點級牌桌註冊表與解散自動回收
`Lobby` SHALL 維護該節點所有開啟中與對局中之牌桌註冊表（以桌長帳號不分大小寫索引，並以節點名、進程啟動加密隨機世代碼與遞增序號配置跨重啟唯一之 `TableID`），將注入的 `HandSettler`、`BotFactory`、`BlockChecker` 與 `NodeName` 傳遞給新建之 `table.Table`。入座人數僅於 `Table.Join` 成功後反映；當任一牌桌因桌長離桌、斷線或關閉而解散（`<-tbl.Done()`）時，Lobby Actor MUST 自動自註冊表移除該桌、將仍掛載於該桌之連線切回閒置狀態並派發 `TableDetachedEvent`。

#### Scenario: 桌長離桌或斷線後自動清理牌桌註冊表
- **WHEN** 桌長 `Alice` 開桌且成員 `Bob` 加入後，`Alice` 執行 `/leave` 或意外斷線
- **THEN** 牌桌解散並自動自 `Lobby` 註冊表移除，`Alice` 與 `Bob` 的位置皆恢復為閒置並收到 `TableDetachedEvent`，之後 `/table` 與 `/free` 不再列出該桌

#### Scenario: 加入牌桌失敗不汙染會話位置與人數
- **WHEN** 閒置玩家嘗試加入密碼錯誤、已滿、不存在或存在黑名單衝突的牌桌
- **THEN** 該玩家維持閒置狀態，目標牌桌之已入座人數與座位分配維持不變

#### Scenario: 相同節點名稱重啟後開桌配置不同啟動世代之唯一 TableID
- **WHEN** 兩個先後建立之 `Lobby` 實例使用相同 `NodeName`（例如 `qkmj-node-1`）且各自開設第 1 張牌桌
- **THEN** 兩張牌桌取得包含不同啟動世代碼之唯一 `TableID`，不會在日誌或下游結算中重用相同 `TableID`
