# lobby/session-commands Specification

## Purpose

定義 `internal/lobby` 之純函式斜線指令解析、玩家位置狀態權限檢查、經典 QKMJ 查詢／牌桌／私訊／邀請指令、現代擴充指令（AI 召喚／移除、靜音、黑名單與 RBAC 管理指令），以及同桌防串通與廢除指令拒絕契約。

## Requirements

### Requirement: 純函式斜線指令解析與廢除指令拒絕
`ParseCommand(raw string)` SHALL 為零副作用純函式：將開頭為 `/` 之輸入解析為不分大小寫之強型別 `Command`（支援空白分隔參數與含空白之尾端訊息文字），非 `/` 開頭文字解析為一般對話指令。原版已廢除或不安全指令（`/num`、`/new`、`/show`、`/exec`、`/login`、`/sit`、`/preserve1`）以及未註冊指令 MUST 一律視為未知指令，執行時回傳正體中文提示「沒有這個指令」且不異動狀態。

#### Scenario: 指令大小寫無關與別名正規化
- **WHEN** 呼叫 `ParseCommand("/Free")`、`ParseCommand("/J Alice secret")` 與 `ParseCommand("/list")`
- **THEN** 分別解析為強型別 `CmdFree`、`CmdJoin{Host: "Alice", Password: "secret"}` 與 `CmdPlayer`

#### Scenario: 廢除指令與未知指令遭到拒絕
- **WHEN** 已登入玩家輸入 `/new`、`/exec ls`、`/sit` 或 `/dance`
- **THEN** 系統派發提示事件「沒有這個指令」，牌桌與大廳狀態完全不受影響

### Requirement: 查詢類指令與 /HELP 說明
任何已登入玩家於任何位置 SHALL 皆可執行下列查詢指令（含指定別名）並收到結構化強型別事件回應：`/help`（`/h`）、`/player`（`/p`、`/list`）、`/table`（`/t`）、`/free`、`/lurker`、`/find <名稱>`、`/stat [名稱]`、`/who [桌長]`（`/w`）。`/help` 回傳清單 MUST 不包含管理者指令；`/stat` 查詢包含真人與內建 `QKMJ0`–`QKMJ9` 帳號之金額、排名、上線次數與已玩局數；`/who` 不帶參數於閒置時回傳提示「你要查看那一桌?」。

#### Scenario: 查詢玩家清單、空桌、閒置名單與戰績
- **WHEN** 線上共 3 名玩家（其中 2 名在未滿 4 人的牌桌、1 名閒置），玩家分別執行 `/player`、`/free`、`/lurker`、`/find`、`/stat` 與 `/who`
- **THEN** 各指令分別派發對應強型別事件（含正確人數、桌長與附註、所在牌桌狀態與戰績排名）

#### Scenario: /find 查詢離線帳號與不存在帳號
- **WHEN** 玩家對已離線但已註冊帳號執行 `/find Bob`，以及對不存在帳號執行 `/find Ghost`
- **THEN** 查詢 `Bob` 回報離線狀態與上次登入時間（若有）；查詢 `Ghost` 提示「沒有 Ghost 這個人」

### Requirement: 牌桌生命週期、密碼與桌長控制指令
系統 SHALL 依玩家位置（閒置、桌長、成員）強制驗證牌桌指令：
- `/serv [密碼]`（`/s`、`/open`）：僅閒置可用，套用玩家目前預設附註開新桌並派發 `TableAttachedEvent`；已在桌內時提示「請先離開此桌」。
- `/join <桌長> [密碼]`（`/j`）：僅閒置可用，驗證密碼與黑名單後入座並派發 `TableAttachedEvent`；不設負數餘額門檻。
- `/leave`（`/l`）：成員離桌、桌長解散牌桌；閒置時無副作用。
- `/kick <名稱>`、`/mute [on|off]`、`/ai`（`/addbot`）、`/delbot <座位>`：僅桌長可用；未配置 `BotFactory` 時 `/ai` 回報正體中文訊息「目前未配置 AI 功能」。
- `/note <附註>`：任何位置皆可設定，更新個人記憶附註並同步更新自己擔任桌長中之牌桌附註；`/invite <名稱>` 僅在牌桌內可用且受個人黑名單過濾。

#### Scenario: 閒置開桌前先設附註並搭配密碼入座
- **WHEN** 閒置玩家 `Alice` 先執行 `/note 三缺一` 再執行 `/serv pass123`，接著 `Bob` 以錯誤密碼與正確密碼執行 `/join Alice`
- **THEN** `Alice` 成為桌長且 `/free` 顯示附註「三缺一」；`Bob` 輸入錯誤密碼時留在閒置並收到密碼錯誤提示，輸入正確密碼後成功入座並收到 `TableAttachedEvent`

#### Scenario: 未配置 AI 時桌長呼叫 /ai 回報正體中文提示
- **WHEN** `Lobby` 未注入 `BotFactory`，桌長執行 `/ai` 或 `/addbot`
- **THEN** 系統拒絕召喚並向桌長派發提示事件「目前未配置 AI 功能」，牌桌維持原狀

### Requirement: 大廳對話規則、同桌 /MSG 防串通與個人黑名單
系統 SHALL 維持經典 QKMJ 對話隔離規則：
- 閒置玩家送出非 `/` 一般文字時，MUST NOT 廣播給其他玩家，而回傳正體中文提示建議使用 `/msg` 或加入牌桌。
- 牌桌內玩家送出一般文字時，一律以已驗證伺服器會話之 `Username` 呼叫 `Table.SendChat` 送出（不信任外部自報發話者名稱）。
- `/msg <名稱> <訊息>`：若目標與發送者在**同一張牌桌**，系統 MUST 將其轉為公開同桌對話（呼叫 `Table.SendChat`），徹底禁止同桌私訊串通；若目標不同桌或閒置中，則於雙方無個人黑名單阻擋時送出私訊 `WhisperEvent`。
- 個人指令支援 `/block <名稱>`、`/unblock <名稱>`、`/blocks`、`/beep [on|off]`、`/passwd`（派發 `PasswordPromptEvent` 交由 TUI 進入遮蔽輸入流程）與 `/quit`（`/q`、`/exit` 執行乾淨離線）。

#### Scenario: 同桌玩家使用 /msg 強制轉為公開同桌對話
- **WHEN** `Alice` 與 `Bob` 位於同一張牌桌內，`Alice` 輸入 `/msg Bob 我聽三萬`
- **THEN** 系統將該訊息改送至 `Table.SendChat`，同桌所有成員皆公開收到 `<Alice> 我聽三萬`，絕不產生私下 `WhisperEvent`

#### Scenario: 個人黑名單阻擋跨桌私訊與邀請
- **WHEN** `Bob` 執行 `/block Alice` 後，`Alice` 嘗試對 `Bob` 執行 `/msg Bob 哈囉` 或 `/invite Bob`
- **THEN** `Bob` 不會收到私訊或邀請事件，`Alice` 收到操作受拒提示

### Requirement: 現代 RBAC 管理指令與權限隔離
系統 SHALL 依 `Account` 所持 RBAC 權限控制管理指令，且任何管理指令皆 MUST NOT 出現在一般玩家的 `/help` 清單中；無對應權限者執行時系統拒絕執行且不產生任何副作用：
- `/broadcast <訊息>`：需 `PermServerAnnounce`，向全部在線會話派發 `BroadcastEvent`。
- `/kill <名稱>`：需 `PermUserKick`，強制中斷目標在線會話並執行其離桌清理。
- `/ban <名稱> [時長|perm] [原因]` 與 `/unban <名稱> [原因]`：需 `PermUserBan`，寫入持久封鎖／解封與稽核日誌；封鎖當下若目標在線上，MUST 立即強制中斷其連線。
- `/role <add|del> <名稱> <role>`：需 `PermRoleAssign`，指派或撤銷角色並同步更新目標線上會話快取之角色清單。
- `/shutdown`：需 `RoleAdmin`，觸發建構期注入之優雅關機回呼函式。

#### Scenario: 具權限管理員封鎖線上違規玩家立即踢下線
- **WHEN** 具 `moderator` 角色之帳號對線上玩家 `BadUser` 執行 `/ban BadUser 2h 惡意洗版`
- **THEN** 系統透過 `AccountStore.BanAccount` 寫入封鎖與稽核紀錄，並立即中斷 `BadUser` 的在線會話與清理其牌桌座位

#### Scenario: 一般玩家嘗試執行管理指令無效
- **WHEN** 僅具 `player` 角色之帳號執行 `/broadcast 測試`、`/kill Alice` 或 `/shutdown`
- **THEN** 系統拒絕執行並回覆權限不足提示，不產生任何廣播、踢線或關機動作

### Requirement: VIP 自訂底／台開桌與進桌門檻
系統 SHALL 擴充 `/serv` 與 `/join` 指令以支援 0.95p4+ 底／台設定與 VIP 等級門檻：
- `/serv [底/台] [密碼]`（`/s`、`/open`）同時相容 `/serv`、`/serv <密碼>`（單一參數不含 `/` 為密碼、`500/200`）、`/serv <底/台> [密碼]` 與 `/serv <底> <台> [密碼]`；開桌前刷新最新帳號並依 `rules.ValidateServeStakes` 驗證（`RoleAdmin` 上限 `3000/1500`），越界或格式無效 MUST 明確拒絕並提示個人上限，成功時通知「開桌: 底/台 <底>/<台>」。
- `/join <桌長> [密碼]` 進桌前刷新帳號並依 `rules.CanJoinStakes` 檢查門檻，不足時拒絕並提示等級不夠；`/ai` 召喚內建機器人不受底／台限制。

#### Scenario: /serv 向下相容單一密碼並支援自訂底台與越界拒絕
- **WHEN** 鐵卡玩家 `Alice`（經驗值 `10000`，上限 `1000/500`）先後執行 `/serv pass123`、`/serv 1000/500 pass123`、`/serv 1000 500 pass123` 與 `/serv 2000 1000`
- **THEN** `/serv pass123` 開出 `500/200` 設密桌；`/serv 1000/500 pass123` 與 `/serv 1000 500 pass123` 皆開出 `1000/500` 設密桌並回報「開桌: 底/台 1000/500」；`/serv 2000 1000` 遭明確拒絕並回報鐵卡上限

#### Scenario: /join 依最新經驗值檢查進桌門檻且 RoleAdmin 與 /ai 不受限
- **WHEN** 鐵卡桌長開設 `1000/500` 牌桌，等級 0 玩家、等級 1 錫卡玩家與 `RoleAdmin` 玩家分別執行 `/join`，且桌長呼叫 `/ai` 召喚經驗值為 `0` 之 `QKMJ0`
- **THEN** 等級 0 玩家遭拒並留在閒置；等級 1 錫卡玩家（可進高一級鐵卡桌）、`RoleAdmin` 與 `/ai` 召喚之 `QKMJ0` 皆成功入座

### Requirement: 牌桌底／台與戰績經驗查詢欄位
`/table` 與 `/free` 回傳之 `TableListing` SHALL 附帶每桌之 `Base` 與 `PerFan`；`/stat` 回傳之 `StatEvent` SHALL 附帶帳號累計經驗值 `Exp` 以及目前在線／所在桌狀態（`Online` 與 `HostUsername`）；`/help` 清單 SHALL 同步更新 `/serv [底/台] [密碼]` 說明。

#### Scenario: /free 顯示牌桌底台且 /stat 回報經驗值與在線狀態
- **WHEN** 玩家於 `1000/500` 牌桌內時，另一玩家執行 `/free` 與 `/stat <該玩家>`
- **THEN** `/free` 之 `TableListing` 包含 `Base=1000`、`PerFan=500`；`/stat` 之 `StatEvent` 包含帳號 `Exp`、在線狀態與所在桌長名稱
