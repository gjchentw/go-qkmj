# tui/shell-and-inputs Specification

## Purpose

定義 `internal/tui` 基於 `bubbletea/v2` 之單一會話狀態機（連線／登入問答／大廳／等桌／打牌）、五種單一焦點輸入模式與鍵盤操作契約、95p3+ 擴充宣告按鍵流、字素感知中文輸入列與歷史紀錄、非凍結事件與提醒機制，以及 `cmd/qkmj --local-tui` 本機試玩整合。

## Requirements

### Requirement: 單一會話頂層狀態機與非凍結登入問答流程
`internal/tui` SHALL 以 `bubbletea/v2` `Model` 實作單一會話狀態機，僅透過強型別 `lobby`／`table`／`rules` 介面互動（MUST NOT 匯入 `internal/store` 或 `internal/bot`），涵蓋 `WaitName`、`WaitPassword`、`WaitNewUser`、`WaitNewPassword`、`WaitConfirmPassword`、`WaitKillDup`、`Lobby`、`AtTable` 與 `Playing`。登入與 `/passwd` 問答皆於列 23 欄 11 進行，密碼以 `*` 遮蔽，連錯 3 次結束會話，且問答與「按 Enter 繼續」期間 MUST 持續非同步接收大廳／牌桌事件與計時更新、絕不凍結。`Model` MUST 提供冪等且併發安全之 `Close(ctx, reason)` 清理契約，於任何非正常退出時立即解除事件等待器阻塞、中止或回收競態中的認證會話，並確實通知 `Lobby.Disconnect`。

#### Scenario: 完整登入、重複登入踢除與 /passwd 遮蔽輸入
- **WHEN** 玩家輸入已存在且在線上的帳號名稱與正確密碼，於 `WaitKillDup` 回答 `y`，登入後執行 `/passwd`
- **THEN** 密碼輸入全程以 `*` 遮蔽，回答 `y` 後以 `forceKickDuplicate=true` 完成登入並載入個人偏好與大廳畫面；`/passwd` 依序完成舊密碼與新密碼驗證且不凍結大廳事件

#### Scenario: 異常退出呼叫 Model.Close 冪等清理並防護登入競態孤兒會話
- **WHEN** 案例 A：已登入會話未經 `/quit` 或 `Ctrl+C` 即遭外部呼叫 `Model.Close(ctx, lobby.DisconnectClientClosed)` 兩次；案例 B：登入 RPC 進行中會話即被 `Close`（或按 `Ctrl+C`），而底層 `Login` 恰好剛完成註冊
- **THEN** 案例 A 僅呼叫一次 `Lobby.Disconnect(..., DisconnectClientClosed)` 且立即解除所有大廳／牌桌事件等待器阻塞（零 goroutine 洩漏）；案例 B 立即對剛建立之會話補發 `Lobby.Disconnect`，不殘留孤兒在線帳號

### Requirement: 五種單一焦點輸入模式、TAB 記憶與打字不搶焦點
打牌畫面 SHALL 嚴格維持六種單一焦點輸入模式：`ModeTalk`、`ModePlay`、`ModeAction`、`ModeChow`、`ModeContinue`（四圈統計「在此按鍵繼續」確認）與 `ModePrompt`。`TAB` 僅於打牌畫面在 `ModeTalk` 與記憶之遊戲模式間切換；處於 `ModeTalk` 時收到新局、摸牌、可宣告或四圈統計出現皆 MUST 保留輸入列不搶焦點並更新記憶模式；`tea.View` 預設不攔截滑鼠事件。

#### Scenario: 對話模式中出現可碰提示絕不搶焦點
- **WHEN** 玩家正在打牌畫面 `ModeTalk` 輸入「等等」，此時對家打出可碰之牌
- **THEN** 輸入列仍保留「等等」且游標停於輸入列，右側動作列反白「無」與「碰」；玩家按 TAB 後立即進入 `ModeAction` 且原本選項完整保留

#### Scenario: 四圈統計畫面出現與繼續模式 TAB 切換及按鍵規則
- **WHEN** 打完北風北局後玩家在胡牌畫面與金額統計各按一次 Enter 進入四圈統計畫面：先直接按 Enter（輸入列為空），再輸入一句聊天送出，接著按 TAB 進入繼續模式按 A／Ctrl-L／TAB，最後再按 TAB 後按 Space（或 Enter）確認
- **THEN** 統計出現時焦點為 `ModeTalk` 且保留輸入列，直接按 Enter 不送出確認、聊天正常送出；按 TAB 進入 `ModeContinue` 時游標停於 `(16,21)`，按 A 無作用、按 `Ctrl-L` 重繪且仍留於 `ModeContinue`（游標 `(16,21)`）、按 TAB 回 `ModeTalk`；於 `ModeContinue` 按 Space（或 Enter）送出 `ActionReady`、畫面改顯示 `開始新的牌局...`、焦點回 `ModeTalk` 且記憶模式設為 `ModePlay`

### Requirement: 宣告視窗結束自動歸位與焦點清理
當他家完成吃／碰／槓宣告、牌局胡牌／流局結算、牌局中止、結算寫入失敗或他家進入摸牌導致現有宣告視窗關閉時，系統 MUST 清除所有宣告與子選擇狀態，並將殘留之 `ModeAction`/`ModeChow`（含 `TAB` 記憶模式）歸位回 `ModePlay`，同時絕不搶奪使用中的 `ModeTalk` 或 `ModePrompt` 焦點；收到 `SettlementFailedEvent` 時 MUST 額外清除覆蓋層、停止思考計時、將牌桌狀態同步回 `Open`，並以不暴露底層錯誤鏈之友善正體中文訊息提示玩家。

#### Scenario: 他家搶先副露或胡牌時自動歸位且不殘留動作列焦點
- **WHEN** 玩家正處於 `ModeAction`（或已於 `ModeTalk` 打字且記憶模式為 `ModeAction`）等待決定是否吃牌，此時他家優先碰牌或直接胡牌結算
- **THEN** 系統立即清除宣告提示並將動作焦點與 `TAB` 記憶模式歸位至 `ModePlay`（若原為 `ModeTalk` 則持續保留輸入列焦點與文字），畫面動作列不殘留任何反白

#### Scenario: 結算寫入失敗時顯示友善中文訊息並同步清理動作列與計時狀態
- **WHEN** 玩家於打牌中收到含底層資料庫／網路錯誤之 `SettlementFailedEvent`
- **THEN** 系統向玩家顯示不暴露原始技術錯誤細節的友善正體中文提示、清除覆蓋層與宣告提示列（不搶走使用中之 `ModeTalk` 焦點）、停止思考計時並將牌桌狀態重設為 `Open`

### Requirement: 完整純鍵盤打牌、95p3+ 擴充宣告與雙重游標指示
系統 SHALL 支援純鍵盤操作與「反白高亮＋硬體游標」雙重指示：`ModePlay` 未宣告聽牌時按鍵摸切，出牌階段按 `5` 可切換待確認聽牌（再按 `5` 取消）並在手牌 `A`–`Q` 選打任一張牌附帶 `DeclareRiichi`；每次進入出牌階段選牌焦點預設停於最右端 `(15,45)`，出牌期間背景快照刷新 MUST 保留手動游標；已宣告聽牌後由系統自動摸打並停游標於 `(15,45)`；`ModeAction` 支援 `0`–`5`（自身宣告按 `5` 視同先選「無」並切換出牌待確認聽牌）與 `6` 九么九和；局間依胡牌／流局／四圈統計節奏確認。

#### Scenario: 代號大小寫出牌、多組吃法選擇與胡牌兩段 Enter 節奏
- **WHEN** 玩家於出牌階段按 `Shift+C` 出牌，隨後在兩種吃法（`234`、`345`）時按 `3` 選吃，最後於一般胡牌畫面按 `Space` 再連按兩次 `Enter`
- **THEN** `Shift+C` 立即送出第 3 張手牌的 `ActionDiscard`；按 `3` 立即送出 `345` 的 `ActionChooseChow`；胡牌畫面按 `Space` 無效，第一次 `Enter` 切至金額統計，第二次 `Enter` 送出 `ActionReady`

#### Scenario: 六項動作列選聽與已宣告聽牌期間鎖定手動摸切
- **WHEN** 玩家於出牌階段按 `5` 切換待確認聽牌並出牌宣告成立（或於自身宣告 `ModeAction` 選 `5` 硬體游標位於 `(13, 74)` 放棄自身宣告進入待確認聽牌後出牌），隨後在 `ModePlay` 按 `5`、`Enter`、`Space` 或 `a`–`q`，再按 `TAB` 對話，最後摸到可自摸之牌
- **THEN** 出牌附帶 `DeclareRiichi: true` 完成聽牌宣告；已宣告期間 `ModePlay` 手動摸切鍵與 `5` 皆無效且不顯示「摸牌」徽章，`TAB` 正常切換對話，摸到可自摸牌時進入 `ModeAction` 僅提供「無」與「胡」

#### Scenario: 出牌階段按 5 切換待確認聽牌並直接於手牌區選打任意一張牌
- **WHEN** 未宣告聽牌的玩家於 `ModePlay` 出牌階段先按 `5`、再按一次 `5` 取消、再次按 `5` 並按手牌代號 `c`（或方向鍵移至任一張按 `Enter`）；另於等待他家或摸牌階段按 `5`
- **THEN** 第一次按 `5` 使 `(14, 74)`「聽」反白且游標留在手牌區、第二次按 `5` 取消反白、第三次按 `5` 後打牌送出 `ActionDiscard{Tile: C, DeclareRiichi: true}` 並清除待確認狀態；非出牌階段按 `5` 無任何作用

#### Scenario: 自身宣告模式按 5 視同放棄自身宣告並進入待確認聽牌，他家出牌視窗按 5 無效
- **WHEN** 玩家於自身宣告 `ModeAction`（如可自摸或暗槓）按 `5`；另於他家出牌之宣告視窗（如可碰）按 `5`
- **THEN** 自身宣告按 `5` 立即送出 `SelfDeclarePass`、回到 `ModePlay` 出牌階段（游標位於最右 `Q`）並點亮 `(14, 74)`「聽」待確認；他家出牌宣告視窗按 `5` 毫無作用

#### Scenario: 打完一將時金額統計 Enter 銜接四圈統計而非立即送出 ActionReady
- **WHEN** 北風北局閒家胡牌使會話收到 `HandSettledEvent` 與 `RoundCycleCompletedEvent`，玩家依序於胡牌畫面按 `Enter`、於金額統計按 `Enter`
- **THEN** 第二次 `Enter` 尚不送出 `ActionReady`，而是清除輸入列提示並切至四圈統計畫面（`ModeTalk`，記憶模式 `ModeContinue`），待玩家按 `TAB` 再按 `Enter`/`Space` 方送出 `ActionReady`

#### Scenario: 莊家開局未補花與新局進牌游標預設停於 Q，出牌中快照刷新保留手動選牌
- **WHEN** 玩家坐 1 號位做莊開局拿到 17 張牌（未觸發開局補花）進入出牌階段直接按 `Enter`；另於下一手先按 `←` 移至 `P` 後收到一次背景快照刷新再按 `Enter`
- **THEN** 開局游標預設位於最右端 `Q`（`(15,45)`）並直接打出第 17 張進牌；手動移至 `P` 後之背景快照不重置游標，按 `Enter` 打出 `P` 對應之手牌

### Requirement: 字素感知輸入列編輯、輸入歷史、功能鍵與全域按鍵
在 `ModeTalk` 中，輸入列 SHALL 以字素／rune 為單位編輯並依顯示寬度限制長度（大廳 63 欄、打牌 43 欄），支援游標處插入中英文、`←`/`→` 移動、`Backspace`/`Ctrl-H`、`Ctrl-D`、`Ctrl-A`、`Ctrl-E`、`Ctrl-U` 與 `Enter` 送出（以 `/` 開頭或一般文字皆透過 `Lobby.ExecuteLine` 交由後端處理），MUST NOT 切斷多位元組 UTF-8 中文字。系統 SHALL 保存至少 50 筆輸入歷史（`↑`/`Ctrl-P` 往前、`↓`/`Ctrl-N` 往後），並支援個人偏好之 `F1`–`F4` 功能鍵快捷執行指令。任意狀態下皆 SHALL 支援 `Ctrl-L` 完整重繪與 `Ctrl-C` 經由冪等清理契約呼叫 `Lobby.Disconnect` 後退出。

#### Scenario: 中文輸入編輯不切半字與輸入歷史瀏覽
- **WHEN** 玩家於輸入列輸入「碰碰胡」後按 `Backspace` 送出「碰碰」，再輸入 `/free` 送出，接著按 `↑`
- **THEN** 「碰碰胡」刪除後成為完整「碰碰」（無亂碼），按 `↑` 後輸入列載入 `/free` 且游標位於行尾

#### Scenario: Ctrl-C 退出與外部 Close 不重複斷線
- **WHEN** 已登入玩家按下 `Ctrl-C` 觸發退出，隨後外層閘道於程式結束後再呼叫 `Model.Close(ctx, lobby.DisconnectClientClosed)`
- **THEN** `Lobby.Disconnect` 僅針對該會話有效執行一次（以 `DisconnectQuit` 離開），後續 `Model.Close` 冪等回傳 `nil` 不產生錯誤日誌

### Requirement: cmd/qkmj --local-tui 本機試玩入口
`cmd/qkmj` SHALL 支援 `--local-tui` 命令列旗標：啟動本機 SQLite 儲存層、`Lobby` Actor 與 AI 池（已設定 `GEMINI_API_KEY` 時使用 Google AI，未設定時自動掛載使用內建 `bot.NewHeuristicPolicy()` 之 `bot.Pool`，讓本機開桌後可直接 `/ai` 召喚 3 位 AI 完整開打），於標準終端執行 `internal/tui` 程式，並於退出時依序完成 `Lobby.Close()` 與 `Store.Close()` 優雅關機。

#### Scenario: 未設 GEMINI_API_KEY 時以 --local-tui 啟動仍可呼叫 /ai 開打
- **WHEN** 開發者未設定 `GEMINI_API_KEY`，以 `--local-tui --store-dsn=:memory:` 建構本機 TUI 執行環境並開桌呼叫 `/ai`
- **THEN** 系統掛載內建 Heuristic AI `bot.Pool`，`/ai` 成功召喚 `QKMJ0`–`QKMJ9` 入座，且不洩漏任何 goroutine

### Requirement: AI 破產救濟事件餘額同步與系統通知
收到強型別 `table.BotReliefEvent` 時，`internal/tui` SHALL 即時更新本地 `tableSummary.Seats` 中該席餘額為 `NewBalance`，絕不搶奪使用中之輸入列焦點：非結算疊加期間 SHALL 立即於牌桌訊息區附上正體中文救濟系統通知（含實際 `NewBalance`，若有扣除經驗值或降級亦同步呈現）；處於結算疊加畫面（`OverlayWin`／`OverlaySettle`／`OverlayDraw`）期間 SHALL 暫存通知，待離開 `OverlaySettle`／`OverlayDraw`（或直接收到 `HandStartedEvent`）時依序沖洗輸出；若遇離桌、牌局中止、結算失敗或解散則安全清空暫存。

#### Scenario: 收到 BotReliefEvent 即時更新席位餘額並顯示系統救濟通知
- **WHEN** 玩家位於等桌或非結算疊加之打牌畫面（含 `ModeTalk` 輸入文字中），收到 `table.BotReliefEvent{Seat: Seat2, Username: "QKMJ0", OldBalance: -3000, NewBalance: 20000, ExpPenalty: 2300}`
- **THEN** 該座位顯示餘額立即更新為 `20000`，牌桌訊息區新增包含 `QKMJ0`、`20000` 與扣除經驗值 `2300` 之繁體中文系統救濟通知，且玩家輸入列文字與焦點維持不變

#### Scenario: 北四結算疊加期間收到 BotReliefEvent 延後揭曉餘額與通知至離開金額統計
- **WHEN** 北風北局結束使會話依序收到 `HandSettledEvent`、`RoundCycleCompletedEvent` 與 `BotReliefEvent{Seat: Seat2, Username: "QKMJ0", OldBalance: -3000, NewBalance: 20000, ExpPenalty: 2300}`，隨後玩家先後於 `OverlayWin` 按第 1 次 `<ENTER>`、於 `OverlaySettle` 按第 2 次 `<ENTER>` 進入 `OverlayCycleStats`
- **THEN** 於 `OverlayWin` 與 `OverlaySettle` 期間，右側 `QKMJ0` 顯示結算前餘額且牌桌訊息區尚未出現救濟通知；第 2 次 `<ENTER>` 進入 `OverlayCycleStats` 當下，右側 `QKMJ0` 立即更新為 `20000` 且牌桌訊息區同步印出 `QKMJ0` 獲得救濟金補回 `20000` 之系統通知

#### Scenario: 結算疊加期間發生離桌或牌局中止時安全清空暫存救濟通知
- **WHEN** 會話於 `OverlayWin` 期間已暫存一筆 `BotReliefEvent` 通知，尚未離開 `OverlaySettle` 即收到 `SeatLeftEvent`（退回等桌）或 `MatchAbortedEvent`／`DissolvedEvent`
- **THEN** 暫存救濟通知與結算快照皆被清空，後續重開牌局或進入大廳時不會重複或錯置輸出舊局救濟公告

### Requirement: 結算疊加期間本地摘要同步與離場清理
收到 `rules.HandSettledEvent` 時，`internal/tui` SHALL 同步將各席結算後金額（`After`）寫入本地 `tableSummary.Seats`，並保留 `Settled` 快照供結算疊加畫面顯示結算前金額，確保未收非同步快照前快速離開金額統計仍立即呈現正確結算後餘額；後端 DB 同步原子入帳不變，結算疊加期間執行 `/stat` 或斷線重登一律反映最新資料庫餘額。

#### Scenario: 未收到非同步快照前快速連按兩次 Enter 仍能立即顯示結算後餘額
- **WHEN** 會話收到 `rules.HandSettledEvent`（尚未收到後續 `tableSnapshotMsg`），玩家於 `OverlayWin` 迅速按兩次 `<ENTER>` 依序經過 `OverlaySettle` 進入 `OverlayNone`
- **THEN** `OverlayWin` 與 `OverlaySettle` 期間右側皆顯示結算前金額（`Before`）；第二次 `<ENTER>` 離開 `OverlaySettle` 當下，右側玩家名單立即顯示結算後金額（`After`），不需等待非同步快照回傳

### Requirement: 登入問候與 /stat 依持久化 VIP 等級與分級補血呈現
`FormatLoginGreeting` 與 `FormatStatLines` SHALL 一律依帳號持久化之 `VIPLevel`（而非由 `Exp` 單獨推導）顯示等級名稱與底／台上限。當登入觸發補血（`ReliefGranted=true`）時，登入問候 MUST 顯示該等級實際補回之目標金額與扣除之經驗值（`ExpPenalty`）；若因扣除經驗值導致降級（`NewVIPLevel < OldVIPLevel`），MUST 額外附上一行正體中文降級提示。

#### Scenario: 登入觸發高階分級補血且經驗值不足導致降級時完整提示
- **WHEN** 原本為鐵卡之玩家登入觸發補血回 `50000`、扣除 `1000` 經驗值並降級為錫卡
- **THEN** 登入問候顯示等級為錫卡（底/台上限 `600/300`）、補血通知包含目標金額 `50000` 與扣除經驗值 `1000`，並附註已由鐵卡降級為錫卡之正體中文提示

### Requirement: 登入帳號輸入長度上限與格式提示
`internal/tui` 於登入帳號輸入階段（`PhaseWaitName`）SHALL 限制最多輸入 10 個字元，且當底層回傳 `ErrInvalidUsername` 時，MUST 顯示「帳號名稱格式不合法（限 1–10 位英數字）」。10 字元帳號於牌桌右側玩家列表與四圈統計畫面皆 MUST 完整顯示不被截斷。

#### Scenario: 帳號輸入列限制最多 10 字元且 10 字元帳號在牌桌完整顯示
- **WHEN** 玩家於登入畫面貼上 12 字元帳號名稱，以及使用 10 字元帳號進入牌桌與四圈統計畫面
- **THEN** 帳號輸入列僅保留前 10 字元；牌桌右側與四圈統計皆完整呈現該 10 字元帳號無截斷
