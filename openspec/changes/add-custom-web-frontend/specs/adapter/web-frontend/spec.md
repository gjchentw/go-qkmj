# adapter/web-frontend Specification

## Purpose

定義 `go-qkmj` 自建客製化 `xterm.js` Web 前端體驗契約，涵蓋與 `go-kittyd` 字型 Overlay 整合、連線狀態與手動重連、buffer 重繪高解析 PNG 截圖、分組 Slash Command 快捷選單、行動裝置專屬可收合底部操作列與全螢幕切換。

## ADDED Requirements

### Requirement: 內嵌客製前端與 go-kittyd 字型 Overlay
`go-qkmj` SHALL 於 `web/frontend/` 自建並嵌入客製化 `xterm.js` 前端靜態資產，透過 `kittyd.Config.Dist` 之 Overlay `http.FileSystem` 掛載：優先供應客製 `index.html` 與 JS/CSS，缺失路徑（含 `Sarasa Fixed TC` WOFF2 字型 chunks）自動回落至 `go-kittyd/frontend.GetFileSystem()`，且無須修改 `go-kittyd`。

#### Scenario: Overlay 同時提供客製入口與 go-kittyd 內嵌字型
- **WHEN** `web.Gateway` 啟動並收到 `GET /`、`GET /dist/assets/*` 與 `GET /dist/fonts/*` 請求
- **THEN** `/` 與客製資產由 `web/frontend` 供應並維持 `#kittyd-config` 注入，字型請求由 `go-kittyd` 內嵌檔案系統成功回傳

### Requirement: 連線狀態燈號與手動重新連線
客製前端 SHALL 顯示 WebSocket 連線狀態（連線中／已連線／已斷線）；斷線時 MUST NOT 自動重連，並 SHALL 顯示「重新連線」按鈕，點擊後無須重新整理頁面即可重置畫面並建立新的 `wss://` 連線。

#### Scenario: 斷線後點擊重新連線免 refresh 建立新會話
- **WHEN** WebSocket 連線中斷使狀態轉為「已斷線」後，使用者點擊「重新連線」按鈕
- **THEN** 前端重置終端機畫面、重新連線至原 `wsPath`、狀態轉回「連線中」並於開啟後轉為「已連線」且重送終端尺寸

### Requirement: 終端機 Buffer 重繪高解析 PNG 截圖
客製前端 SHALL 提供「複製截圖」與「下載截圖」功能，直接由 `xterm.js` `term.buffer.active` 重繪為高解析（至少 2× DPR）2D PNG Canvas（支援 WebGL 與 DOM fallback），並支援剪貼簿寫入與檔案下載（行動端若支援 Web Share API 檔案分享則優先使用）。

#### Scenario: 複製或下載截圖產生清晰 PNG 並回饋結果
- **WHEN** 使用者在連線中或斷線後點擊「複製截圖」或「下載截圖」
- **THEN** 前端以目前主題色彩與 `Sarasa Fixed TC` 字型重繪目前 `80×24` 緩衝區為 PNG，並分別寫入剪貼簿或觸發檔案下載／分享，同時以非阻塞 Toast 顯示成功或失敗原因

### Requirement: 分組 Slash Command 快捷選單
客製前端 SHALL 提供分組快捷選單（大廳：`/table`、`/free`、`/player`、`/serv`、`/join `；牌桌：`/who`、`/ai`、`/delbot`、`/leave`；其他：`/stat`、`/help`、`/beep`、`/quit`）。無參數指令點擊後直接送出含 `\r`；有參數指令僅預填文字並 focus 終端機。

#### Scenario: 無參數指令自動送出而有參數指令僅預填
- **WHEN** 使用者從快捷選單分別點擊 `/table` 與 `/join `
- **THEN** `/table` 送出 `"/table\r"` 至 WebSocket；`/join ` 僅送出 `"/join "`（無 `\r`）並將焦點交回終端機等待輸入桌長帳號

### Requirement: 行動裝置專屬可收合底部操作列
客製前端 SHALL 僅在行動裝置／觸控環境（手機、平板）顯示可收合之底部操作列，包含動作鍵（`0` 過、`1` 吃、`2` 碰、`3` 槓、`4` 胡、`5` 聽、`6` 九）、導覽鍵（`Esc`、`Tab`、`Enter`、`Space`、`←`、`→`）與快速打牌鍵（`A`–`Q`）；桌面滑鼠環境預設 MUST 隱藏此操作列。

#### Scenario: 行動裝置展開底部操作列並送出對應按鍵
- **WHEN** 觸控裝置開啟網頁並展開底部操作列後點擊 `4 胡`、`A` 或 `←`
- **THEN** 前端透過 WebSocket 送出對應字元序列（`"4"`、`"a"`、`"\x1b[D"`），且展開／收合時重新計算終端機縮放高度避免遮蔽畫面

#### Scenario: 桌面環境隱藏底部操作列
- **WHEN** 使用者以桌面滑鼠環境（`pointer: fine` 且支援 `hover`）開啟網頁
- **THEN** 底部打牌與導覽操作列預設隱藏，不佔用 `80×24` 終端機顯示高度

### Requirement: 全螢幕切換與響應式排版
客製前端 SHALL 提供全螢幕切換按鈕（瀏覽器不支援時安全降級），且在工具列與行動裝置操作列狀態切換時維持 `80×24` 完整可見不裁切。

#### Scenario: 切換全螢幕不裁切終端機畫面
- **WHEN** 使用者點擊全螢幕切換按鈕或旋轉行動裝置螢幕方向
- **THEN** 視窗進入／退出全螢幕並重新觸發固定格線排版，完整顯示全部 `80×24` 內容
