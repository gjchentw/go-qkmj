# Spec Delta

## MODIFIED Requirements

### Requirement: 預設 motd.txt 與熱重載純文字 MOTD 讀取
儲存庫 SHALL 提供預設兩行 `motd.txt`（第 1 行 `※ 本站為重製 QKMJ，原始碼與 QKMJ 發展史：`，第 2 行 `https://github.com/gjchentw/go-qkmj`），每行顯示寬度皆不超過 74 欄以確保網址不折行。`cmd/qkmj` SHALL 提供 `--motd-file` 旗標與 `QKMJ_MOTD_FILE` 環境變數（預設 `"motd.txt"`，空字串停用，旗標優先）並熱重載讀取（上限 8 KiB、最多 16 列，過濾 ASCII 控制字元）；檔案缺失或讀取失敗時 MUST 僅記日誌並回傳空結果。

#### Scenario: 預設 motd.txt 兩行皆不超過 74 欄且網址獨立成行
- **WHEN** `newFileMOTDProvider` 讀取儲存庫預設 `motd.txt`
- **THEN** 回傳精確兩行 `※ 本站為重製 QKMJ，原始碼與 QKMJ 發展史：` 與 `https://github.com/gjchentw/go-qkmj`，且兩行皆遠低於 74 欄不折斷網址

#### Scenario: 更新 MOTD 檔案後新連線即時看到最新公告且不需重啟
- **WHEN** `cmd/qkmj` 以 `--motd-file` 指向暫存檔啟動，先後於檔案寫入 `"第一版公告"` 與 `"第二版公告\x1b[31m"` 並各建立一次連線
- **THEN** 兩次連線分別即時取得 `"第一版公告"` 與過濾跳脫控制字元後的 `"第二版公告[31m"`（不含 `\x1b`），無須重啟伺服器；刪除檔案或以 `--motd-file=""` 啟動時仍可正常進入大廳
