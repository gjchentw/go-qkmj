# Tasks

## 1. 修正 Slash Command 下拉選單視窗邊界定位

- [x] 1.1 修改 `web/frontend/src/style.css`：將 `.cmd-popover` 改為 `position: fixed; top: 0; left: 0;`（移除 `right: 0`）。
- [x] 1.2 修改 `web/frontend/src/main.ts`：新增 `positionCmdPopover()` 依按鈕座標與 viewport 寬高動態夾在安全邊界內（`>= 8px`），於開啟選單及 `resize`/`orientationchange` 時更新位置。

## 2. 驗證與 Pre-Archive Gate

- [x] 2.1 執行 `make web-build`、`make check && GOWORK=off make check` 與 `openspec validate clamp-command-popover-viewport --strict`。
