# Design

## Context

目前專案文件（`README.md`、`README.en.md`、`docs/player-guide.md`）中的連線範例皆為 `localhost`。新增專屬的 `docs/sites.md` 集中管理運行中的公開站台，並在首頁與玩家手冊提供清楚入口。

## Decisions

### 1. 獨立 `docs/sites.md` 表格結構
以正體中文撰寫，表格欄位保持精簡、方便未來擴充：
- 站台（Site）
- 瀏覽器（HTTPS）
- BBS WSS（Telnet）
- SSH
- 備註

目前收錄唯一公開站台：
- 站台：`qkmj.win`
- HTTPS：`https://qkmj.win/`
- WSS：`wss://qkmj.win`
- SSH：`ssh go.qkmj.win`

並附簡短說明：歡迎其他自架 `go-qkmj` 的站長直接開 PR 或 Issue 登錄（維持專案自由回饋風格，不要求制式表單）。

### 2. `README.md` / `README.en.md` / `docs/player-guide.md` 連動
- `README.md`：在「快速開始」前新增簡潔的「公開站台（立即試玩）」區塊，並將 `docs/sites.md` 加入「文件導覽」。
- `README.en.md`：在 `Quick Start` 前新增 `Public Sites` 區塊，並將 `docs/sites.md` 加入 `Documentation`。
- `docs/player-guide.md`：在頁首導覽列與「一、連線方式」開頭加入提示與 `docs/sites.md` 連結。

## Risks / Trade-offs

- 無：純 Markdown 文件新增與更新。
