## ADDED Requirements

### Requirement: 固定使用 xterm.js 內建 DOM 渲染器（不載入 WebGL）
客製前端 SHALL 一律使用 `xterm.js` 內建 DOM 渲染器繪製終端機畫面，MUST NOT 安裝或載入 `@xterm/addon-webgl` 或建立 WebGL2 渲染 context，亦不提供網址參數或工具列切換 WebGL 渲染器之入口。固定格線容器 `#terminal-wrap` MUST NOT 於未縮放狀態下無條件設定 `will-change: transform`，並 SHALL 於字型載入完成或字級變更時觸發 DOM 渲染器完整重繪，確保舊版 ChromeOS／ARM GPU 平板與現代裝置皆可穩定呈現完整 `80×24` 畫面。

#### Scenario: 老舊 GPU 平板連線後以 DOM 渲染器正常顯示登入與牌桌畫面
- **WHEN** 使用者於不支援或具 WebGL2 驅動缺陷之裝置（如 EOL Acer Chromebook Tab 10／Mali-T860）開啟 `https://<host>/` 並完成 WebSocket 連線
- **THEN** 前端不建立任何 WebGL2 context、不載入 `@xterm/addon-webgl`，直接以 `xterm.js` DOM 渲染器完整呈現 `Sarasa Fixed TC` 字型之 `80×24` 登入與牌桌畫面

#### Scenario: 字型延遲載入完成後 DOM 渲染器自動重繪並重新對齊
- **WHEN** `Sarasa Fixed TC` WOFF2 字型區塊於終端機開啟後才觸發 `document.fonts` `loadingdone` 事件，或視窗尺寸變動導致字級改變
- **THEN** 前端觸發 `xterm.js` DOM 渲染器完整重繪與固定格線重新排版，不殘留錯位字元且未縮放時不額外套用 GPU 合成層 `will-change: transform`

## MODIFIED Requirements

### Requirement: 終端機 Buffer 重繪高解析 PNG 截圖
客製前端 SHALL 提供「複製截圖」與「下載截圖」功能，直接由 `xterm.js` `term.buffer.active` 重繪為高解析（至少 2× DPR）2D PNG Canvas（不依賴 WebGL 畫布，穩定相容 DOM 渲染器與行動端瀏覽器），並支援剪貼簿寫入與檔案下載（行動端若支援 Web Share API 檔案分享則優先使用）。

#### Scenario: 複製或下載截圖產生清晰 PNG 並回饋結果
- **WHEN** 使用者在連線中或斷線後點擊「複製截圖」或「下載截圖」
- **THEN** 前端以目前主題色彩與 `Sarasa Fixed TC` 字型重繪目前 `80×24` 緩衝區為 PNG，並分別寫入剪貼簿或觸發檔案下載／分享，同時以非阻塞 Toast 顯示成功或失敗原因
