# Tasks

## 1. 精簡 Slash Command 下拉選單樣式

- [x] 1.1 修改 `web/frontend/src/style.css`：將 `.cmd-popover`、`.cmd-grid` 與 `.cmd-item` 改為自適應寬度（約 `165px–180px`）之精簡單欄橫向左右對齊下拉選單，並調整觸控點擊內距與移除冗餘 `480px` 斷點規則。

## 2. 驗證與 Pre-Archive Gate

- [x] 2.1 執行 `make web-build`、`make check && GOWORK=off make check` 與 `openspec validate compact-slash-command-dropdown --strict`。
