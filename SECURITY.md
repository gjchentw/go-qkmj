# 安全政策（Security Policy）

## 安全設計基線

`go-qkmj` 在設計階段即針對網路連線麻將與終端服務常見風險建立以下防護基線：

- **帳號與密碼保護**：所有密碼均採用 `Argon2id`（OWASP 記憶體硬化參數、PHC 格式、常數時間比對）雜湊儲存，絕不明文保存或記錄於日誌。
- **防作弊與隱藏資訊隔離（Hidden Info Projection）**：牌牆順序、他家暗牌、暗槓牌面與他家吃碰槓胡提示均嚴格留存於伺服器端 `Table Actor`，在規則允許公開前絕不送往任何用戶端（包含桌長與 AI 玩家）。
- **資料庫安全**：全數採用參數化查詢與語意原子儲存邊界，禁止任何 SQL 字串拼接。
- **強制 TLS 與邊界防禦**：Web 閘道強制啟用 TLS 1.2+，禁止將外部輸入傳入 `os/exec`，並針對慢速消費者與無界 Telnet IAC 子協商實作有界緩衝與背壓驅逐保護。
- **自動化漏洞掃描**：CI 於每次變更自動執行 `govulncheck ./...` 檢查已知 Go 相依套件漏洞。

---

## 支援版本

本專案目前僅針對 `main` 分支與最新發布版本（Latest Release）提供安全性修補。

---

## 如何私密回報安全漏洞

若你在 `go-qkmj` 中發現任何安全漏洞、資訊外洩（包含隱藏牌面洩漏）或拒絕服務風險，**請勿直接建立公開 GitHub Issue**，以免在修補完成前遭到濫用。

請使用 **GitHub Private Vulnerability Reporting** 私密回報：

👉 **[建立私密安全通報（Report a vulnerability）](https://github.com/gjchentw/go-qkmj/security/advisories/new)**

### 回報建議內容

為了協助我們快速定位與驗證，請盡量提供：

1. 受影響的版本或 commit SHA。
2. 問題類型（例如：認證繞過、隱藏資訊外洩、資源耗盡／DoS、協定解析異常等）。
3. 最小重現步驟或概念驗證（PoC）。
4. 若有建議修補方向，歡迎一併附上。

### 處理流程與回應預期

- 我們會盡速於 **72 小時內**確認收到通報並展開評估。
- 在修補完成並發布新版本前，請配合保持資訊不公開（Coordinated Vulnerability Disclosure）。
- 修補發布後，我們將透過 GitHub Security Advisory 公開說明，並依回報者意願致謝。
