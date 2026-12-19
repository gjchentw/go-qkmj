# Delta for store/account-economy

## MODIFIED Requirements

### Requirement: 帳號名稱驗證與保留字頭
系統 SHALL 僅接受符合 `^[0-9A-Za-z]{1,10}$` 之帳號名稱，保存註冊時之原始大小寫供顯示，並以不分大小寫方式執行唯一性與查詢比對。任何以 `qkmj` 開頭（不分大小寫）之名稱為系統保留字頭，真人註冊與密碼登入 MUST 一律拒絕。

#### Scenario: 拒絕不合法字元、重複名稱與保留字頭
- **WHEN** 使用者嘗試以 `小 明`、`alice_1`、11 字元 `AbCdEfGhIj1`、已存在帳號不同大小寫 `ALICE`，或保留字頭 `qkmjHero` 註冊或驗證
- **THEN** 系統拒絕並回傳對應型別錯誤（超長回傳 `ErrInvalidUsername`），不異動資料庫

#### Scenario: 合法英數帳號不分大小寫比對登入
- **WHEN** 使用者以 10 字元內帳號 `Alice99999` 註冊，隨後以 `alice99999` 與正確密碼登入
- **THEN** 系統認證成功並回傳顯示名稱為 `Alice99999` 的帳號資料
