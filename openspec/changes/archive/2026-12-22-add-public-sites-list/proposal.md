# Proposal

## Why

`go-qkmj` 已有正式運作中的公開站台，提供完整的瀏覽器 HTTPS、BBS WSS Telnet 與 SSH 三種連線入口。在專案文件中集中維護一份「公開站台列表（Site List）」，可讓玩家免架站立即上桌體驗，也方便未來社群自架站點加入列表。

## What Changes

- 新增 [`docs/sites.md`](docs/sites.md)（公開站台列表），收錄目前唯一運行中的公開站台：
  - **Web（HTTPS）**：`https://qkmj.win/`
  - **BBS WSS Telnet**：`wss://qkmj.win`（`Sec-WebSocket-Protocol: telnet`）
  - **SSH 終端**：`ssh go.qkmj.win`
  - 附上簡短說明歡迎其他自架站台維運者自由透過 PR 或 Issue 提交登錄（不設制式範本）。
- 更新 [`README.md`](README.md) 與 [`README.en.md`](README.en.md)：
  - 加入「公開站台／Public Sites」區塊直接呈現 `qkmj.win` 三種連線方式與 `docs/sites.md` 連結。
  - 在「文件導覽／Documentation」表格中補上 `docs/sites.md`。
- 更新 [`docs/player-guide.md`](docs/player-guide.md)：
  - 頂部導覽列與「一、連線方式」開頭加入 `docs/sites.md` 連結，讓玩家可直接點選公開站台測試連線。

## Capabilities

### New Capabilities
（無）

### Modified Capabilities
（無；純文件變更，`.openspec.yaml` 已設定 `skip_specs: true`。）

## Impact

- 新增：`docs/sites.md`。
- 修改：`README.md`、`README.en.md`、`docs/player-guide.md`。
- 不影響：任何 Go 或前端程式碼與測試。
