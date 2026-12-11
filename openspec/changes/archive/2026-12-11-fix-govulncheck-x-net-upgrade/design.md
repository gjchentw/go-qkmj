# Design

## Context

詳見 [proposal.md](proposal.md)。CI 失敗點為 `.github/workflows/ci.yml` 之 `Run vulnerability check` 步驟（`GOWORK=off go run golang.org/x/vuln/cmd/govulncheck@latest ./...`），追蹤路徑為：

```
internal/bot/google.go:493:30: bot.GoogleClient.postJSON -> http.Client.Do -> golang.org/x/net/idna.Profile.ToASCII
```

受影響模組版本為 `golang.org/x/net@v0.63.0`，官方安全修補版本為 `>= v0.64.0`（目前最新穩定版本為 `v0.65.0`）。

## Goals / Non-Goals

**Goals:**
- 以最小隔離升級修復 `GO-2026-7051`，讓 CI `govulncheck ./...` 立即恢復綠燈（`exit 0`）。
- 同步將 `go.mod` 語言版本由 `go 1.27.4` 升級至 `go 1.27.5`，消除本機工具鏈執行 `govulncheck` 時之標準函式庫已修補弱點告警。
- 審查 `go.mod` 與 `go.sum` 完整 diff，確認不引入無關套件或本地 `replace` 指令。

**Non-Goals:**
- 不進行整批無關相依大升級（例如非安全修復之 `gin`、`charm.land`、`modernc.org/sqlite` 等留待獨立變更或 Dependabot PR 處理）。
- 不弱化或跳過 `.github/workflows/ci.yml` 中的 `govulncheck` 品質閘門。

## Decisions

### Decision 1: 隔離升級 `golang.org/x/net@v0.65.0` 並對齊 `go 1.27.5`
- **決策**：在 `GOWORK=off` 模式下執行 `go get golang.org/x/net@v0.65.0`（與 `go mod edit -go=1.27.5`）及 `go mod tidy`，檢視 `go.mod`／`go.sum` 連動變動（若有 `golang.org/x/text` 等最小必要相依提升一併核對）。
- **理由**：符合相依管理最小隔離原則——單一安全修復易於審查、回溯與驗證，不混雜無關套件版本異動。
- **考慮過之替代方案**：
  - *執行 `go get -u ./...` 全數升級*：被否決；可能一次牽動大量間接套件，模糊 CI 修復焦點並增加回歸風險。
  - *僅停留在 `go 1.27.4`、只升 `golang.org/x/net`*：雖可讓 CI 過關（CI 已裝 `go1.27.5`），但開發者本機依 `go.mod` 跑 `govulncheck` 仍會誤報 4 筆 stdlib 弱點，因此一併升至 `go 1.27.5` 最一致。

## Risks / Trade-offs

- **[Risk] `golang.org/x/net@v0.65.0` 可能帶動 `golang.org/x/text` 最低版本小幅提升**
  → **Mitigation**：升級後完整檢視 `git diff go.mod go.sum`，並執行 `make check`、`GOWORK=off make check` 與 `govulncheck ./...` 確認完全相容、零漏洞與零回歸。
- **[Risk] `go.mod` 升級為 `go 1.27.5` 後，本地環境需使用 Go 1.27.5（或自動下載工具鏈）**
  → **Mitigation**：CI（`go-version: "1.27.x"`＋`check-latest: true`）與 `Dockerfile`（`golang:1.27-alpine`）皆已支援 `1.27.5`，且 `GOTOOLCHAIN` 預設可自動解析。
