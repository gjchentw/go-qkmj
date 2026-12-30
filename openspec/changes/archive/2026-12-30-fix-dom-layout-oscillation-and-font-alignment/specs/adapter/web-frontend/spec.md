## MODIFIED Requirements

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
