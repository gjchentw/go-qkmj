# Proposal

## Why

預設 `motd.txt` 目前為單行 77–78 欄（`※ 本站為開源重製作品，原始碼與 QKMJ 發展史：https://github.com/gjchentw/go-qkmj`），在大廳 74 欄訊息區內會強制折行並切斷網址，影響閱讀與終端點擊體驗。將其精簡並拆分為兩行後，每行皆遠低於 74 欄，且網址獨立成行不易折斷。

## What Changes

- 更新儲存庫根目錄預設 `motd.txt` 為精簡兩行：
  ```text
  ※ 本站為重製 QKMJ，原始碼與 QKMJ 發展史：
  https://github.com/gjchentw/go-qkmj
  ```
- 新增單元測試驗證儲存庫預設 `motd.txt` 經 `newFileMOTDProvider` 讀取後之內容與每行顯示寬度（Narrow／Wide 皆 `<= 74` 欄，避免折行切斷網址）。

## Capabilities

### New Capabilities

（無新增獨立 capability。）

### Modified Capabilities

- `adapter/node-runtime`: 更新「預設 `motd.txt` 與熱重載純文字 MOTD 讀取」需求中之預設 `motd.txt` 兩行內容與 74 欄寬度約束。

## Impact

- **受影響檔案**：`motd.txt`、`cmd/qkmj/main_test.go`（或對應測試）。
- **零破壞性**：不更動任何執行期介面或 CLI 旗標。
