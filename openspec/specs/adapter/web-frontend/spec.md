# adapter/web-frontend Specification

## Purpose

定義 `go-qkmj` 自建客製化 `xterm.js` Web 前端體驗契約，涵蓋與 `go-kittyd` 字型 Overlay 整合、連線狀態與手動重連、buffer 重繪高解析 PNG 截圖、分組 Slash Command 快捷選單、行動裝置專屬可收合底部操作列與全螢幕切換。

## Requirements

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
客製前端 SHALL 提供「複製截圖」與「下載截圖」功能，直接由 `xterm.js` `term.buffer.active` 重繪為高解析（至少 2× DPR）2D PNG Canvas（不依賴 WebGL 畫布，穩定相容 DOM 渲染器與行動端瀏覽器），並支援剪貼簿寫入與檔案下載（行動端若支援 Web Share API 檔案分享則優先使用）。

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
客製前端 SHALL 提供全螢幕切換按鈕（瀏覽器不支援時安全降級），且在工具列與行動裝置操作列狀態切換或裝置橫直旋轉時維持 `80×24` 完整可見不裁切。固定格線字級計算 MUST 具備收斂與震盪保護機制：在同一視窗尺寸下若因字元高度量化導致相鄰整數字級（`N ↔ N+1`）來回跳動，前端 MUST 於有限次微調內鎖定較小且不超界的字級並停止繼續排程重排，禁止陷入無限縮放迴圈。

#### Scenario: 切換全螢幕不裁切終端機畫面
- **WHEN** 使用者點擊全螢幕切換按鈕或旋轉行動裝置螢幕方向
- **THEN** 視窗進入／退出全螢幕並重新觸發固定格線排版，完整顯示全部 `80×24` 內容

#### Scenario: 橫放臨界高度觸發相鄰字級震盪時自動鎖定收斂
- **WHEN** 平板橫放或縮放至 `DomRenderer` 量化高度使相鄰整數字級 `N` 與 `N+1` 互推的臨界視窗尺寸
- **THEN** 固定格線收斂器於有限次微調內偵測震盪、鎖定較小且不超界的字級 `N`，並停止後續 `requestAnimationFrame` 排版循環，畫面保持穩定不閃動

### Requirement: 固定使用 xterm.js 內建 DOM 渲染器（不載入 WebGL）
客製前端 SHALL 一律使用 `xterm.js` 內建 DOM 渲染器繪製終端機畫面，MUST NOT 安裝或載入 `@xterm/addon-webgl` 或建立 WebGL2 渲染 context，亦不提供網址參數或工具列切換 WebGL 渲染器之入口。固定格線容器 `#terminal-wrap` MUST NOT 於未縮放狀態下無條件設定 `will-change: transform`。前端 SHALL 於開啟終端前預載入 `Sarasa Fixed TC` 之盒線與核心介面字元區塊，並於後續 `document.fonts` `loadingdone` 事件觸發（經防抖合併）時透過公開 `xterm.js` 選項介面清除 `DomRenderer` 內部字寬快取並重新量測與重繪，確保大廳與牌桌邊框於所有延遲載入字型下皆精準對齊。

#### Scenario: 老舊 GPU 平板連線後以 DOM 渲染器正常顯示登入與牌桌畫面
- **WHEN** 使用者於不支援或具 WebGL2 驅動缺陷之裝置（如 EOL Acer Chromebook Tab 10／Mali-T860）開啟 `https://<host>/` 並完成 WebSocket 連線
- **THEN** 前端不建立任何 WebGL2 context、不載入 `@xterm/addon-webgl`，直接以 `xterm.js` DOM 渲染器完整呈現 `Sarasa Fixed TC` 字型之 `80×24` 登入與牌桌畫面

#### Scenario: 字型延遲載入完成後 DOM 渲染器自動重繪並重新對齊
- **WHEN** `Sarasa Fixed TC` WOFF2 字型區塊於終端機開啟後才觸發 `document.fonts` `loadingdone` 事件，或視窗尺寸變動導致字級改變
- **THEN** 前端經防抖後清空 `DomRenderer` 字寬快取、重新量測字元寬度並觸發完整重繪與固定格線收斂排版，大廳與牌桌左右邊框精準對齊且未縮放時不額外套用 GPU 合成層 `will-change: transform`
