# tui/shell-and-inputs Spec Delta

## MODIFIED Requirements

### Requirement: 單一會話頂層狀態機與非凍結登入問答流程
`internal/tui` SHALL 以 `bubbletea/v2` `Model` 實作單一會話狀態機，僅透過強型別 `lobby`／`table`／`rules` 介面互動（MUST NOT 匯入 `internal/store` 或 `internal/bot`），涵蓋 `WaitName`、`WaitPassword`、`WaitNewUser`、`WaitNewPassword`、`WaitConfirmPassword`、`WaitKillDup`、`Lobby`、`AtTable` 與 `Playing`。登入與 `/passwd` 問答皆於列 23 欄 11 進行，密碼以 `*` 遮蔽，連錯 3 次結束會話，且問答與「按 Enter 繼續」期間 MUST 持續非同步接收大廳／牌桌事件與計時更新、絕不凍結。`Model` MUST 提供冪等且併發安全之 `Close(ctx, reason)` 清理契約，於任何非正常退出時立即解除事件等待器阻塞、中止或回收競態中的認證會話，並確實通知 `Lobby.Disconnect`。

#### Scenario: 完整登入、重複登入踢除與 /passwd 遮蔽輸入
- **WHEN** 玩家輸入已存在且在線上的帳號名稱與正確密碼，於 `WaitKillDup` 回答 `y`，登入後執行 `/passwd`
- **THEN** 密碼輸入全程以 `*` 遮蔽，回答 `y` 後以 `forceKickDuplicate=true` 完成登入並載入個人偏好與大廳畫面；`/passwd` 依序完成舊密碼與新密碼驗證且不凍結大廳事件

#### Scenario: 異常退出呼叫 Model.Close 冪等清理並防護登入競態孤兒會話
- **WHEN** 案例 A：已登入會話未經 `/quit` 或 `Ctrl+C` 即遭外部呼叫 `Model.Close(ctx, lobby.DisconnectClientClosed)` 兩次；案例 B：登入 RPC 進行中會話即被 `Close`（或按 `Ctrl+C`），而底層 `Login` 恰好剛完成註冊
- **THEN** 案例 A 僅呼叫一次 `Lobby.Disconnect(..., DisconnectClientClosed)` 且立即解除所有大廳／牌桌事件等待器阻塞（零 goroutine 洩漏）；案例 B 立即對剛建立之會話補發 `Lobby.Disconnect`，不殘留孤兒在線帳號

### Requirement: 字素感知輸入列編輯、輸入歷史、功能鍵與全域按鍵
在 `ModeTalk` 中，輸入列 SHALL 以字素／rune 為單位編輯並依顯示寬度限制長度（大廳 63 欄、打牌 43 欄），支援游標處插入中英文、`←`/`→` 移動、`Backspace`/`Ctrl-H`、`Ctrl-D`、`Ctrl-A`、`Ctrl-E`、`Ctrl-U` 與 `Enter` 送出（以 `/` 開頭或一般文字皆透過 `Lobby.ExecuteLine` 交由後端處理），MUST NOT 切斷多位元組 UTF-8 中文字。系統 SHALL 保存至少 50 筆輸入歷史（`↑`/`Ctrl-P` 往前、`↓`/`Ctrl-N` 往後），並支援個人偏好之 `F1`–`F4` 功能鍵快捷執行指令。任意狀態下皆 SHALL 支援 `Ctrl-L` 完整重繪與 `Ctrl-C` 經由冪等清理契約呼叫 `Lobby.Disconnect` 後退出。

#### Scenario: 中文輸入編輯不切半字與輸入歷史瀏覽
- **WHEN** 玩家於輸入列輸入「碰碰胡」後按 `Backspace` 送出「碰碰」，再輸入 `/free` 送出，接著按 `↑`
- **THEN** 「碰碰胡」刪除後成為完整「碰碰」（無亂碼），按 `↑` 後輸入列載入 `/free` 且游標位於行尾

#### Scenario: Ctrl-C 退出與外部 Close 不重複斷線
- **WHEN** 已登入玩家按下 `Ctrl-C` 觸發退出，隨後外層閘道於程式結束後再呼叫 `Model.Close(ctx, lobby.DisconnectClientClosed)`
- **THEN** `Lobby.Disconnect` 僅針對該會話有效執行一次（以 `DisconnectQuit` 離開），後續 `Model.Close` 冪等回傳 `nil` 不產生錯誤日誌
