# Spec Delta

## MODIFIED Requirements

### Requirement: 安全基線與外部輸入邊界驗證
系統 SHALL 於所有系統邊界驗證外部輸入（帳號名稱、密碼、聊天訊息、斜線指令、終端控制尺寸），並強制遵守以下安全基線：密碼 MUST 使用 `Argon2id`（OWASP 推薦 memory-hard 參數、隨機鹽與 PHC 格式，搭配常數時間比對）雜湊保存；資料庫存取 MUST 僅使用參數化查詢且禁止拼接 SQL 字串；系統 MUST NOT 將任何使用者輸入傳遞至 `os/exec`；由於 Web 終端機不依賴 Cookie 或瀏覽器自動憑證而於 TUI 互動層顯式驗證帳密，WebSocket 入口預設不卡同源（Same-Origin）限制，並提供選配之 `AllowedOrigins` 來源白名單供運維主動啟用。

#### Scenario: 跨站 WebSocket 升級與非法輸入被邊界攔截
- **WHEN** Web 閘道明確啟用 `AllowedOrigins` 白名單後有未授權跨來源網頁嘗試升級 `/` 或 `/ws`，或使用者於登入／斜線指令送入超長或含惡意字元之輸入
- **THEN** Web 閘道層 SHALL 拒絕未授權跨來源升級（`403 Forbidden`），且邊界驗證器 SHALL 拒絕不合法輸入而不影響內部 Actor 或資料庫完整性

#### Scenario: 預設未啟用白名單時允許跨來源 WebSocket 升級
- **WHEN** Web 閘道以預設組態啟動（未設定 `AllowedOrigins`），且來自跨來源網域或反向代理的請求嘗試升級 `/` 或 `/ws`
- **THEN** Web 閘道層 SHALL 放行升級並進入未登入之 TUI 帳密驗證畫面，同時既有最大併發連線數與背壓保護照常生效

#### Scenario: 密碼以 Argon2id PHC 格式安全保存且不暴露雜湊
- **WHEN** 玩家註冊新帳號或修改密碼並隨後查詢帳號資料
- **THEN** 系統 SHALL 以隨機鹽與 Argon2id 產生 PHC 雜湊字串儲存，驗證時採用常數時間比對，且帳號查詢回傳結構不得包含密碼雜湊
