# Design

## Context

詳見 [proposal.md](proposal.md)。本變更將 Web 預設站點標題、HTML meta description、前端 fallback 標題與 TUI 登入歡迎橫幅第 2 行統一改回原版 QKMJ `0.95p3+`／`0.95p5` 之正式名稱 `QKMJ 網路休閒麻將`。

## Goals / Non-Goals

**Goals:**
- 使伺服器端注入之 `<title>`、`#kittyd-config`、`web/frontend/index.html`、`web/frontend/src/main.ts` 與 TUI 歡迎橫幅呈現一致的 `QKMJ 網路休閒麻將` 品牌名稱。
- 維持 `WithUITitle`／`WithUIConfig` 覆寫能力與歡迎橫幅 74 欄寬度限制。

**Non-Goals:**
- 不更動 Go module 路徑、執行檔名稱、節點連線行（`連往 go-qkmj 節點 [...]`）或歷史／說明文件內容。

## Decisions

- **單一標準名稱 `QKMJ 網路休閒麻將`**：直接採用 `0.95p5` 執行檔與 `readme.txt`／`qkmj.faq.txt` 記載的正式中文名稱，避免再混用「台灣十六張麻將」或「休閒麻將」簡稱。
- **前後端預設值同步**：同時更新 `gateway.go`、`index.html` 與 `main.ts` 的 `DEFAULT_CONFIG.title`，確保無論透過 `web.Gateway` 注入或單獨以 Vite 預覽皆顯示一致標題。

## Risks / Trade-offs

- 無實質風險；新歡迎橫幅第 2 行「`歡迎來到 QKMJ 網路休閒麻將`」顯示寬度為 26 欄，遠低於 74 欄上限。
