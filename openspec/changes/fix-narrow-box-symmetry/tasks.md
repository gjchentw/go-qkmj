# Tasks

## 1. Narrow UTF-8 右靠封閉字形與畫布對稱實作

- [x] 1.1 以 TDD 更新 `internal/tui/glyphs.go` 與對應測試（`GlyphSet` 新增 `VR` 與 `CornerR` 欄位；`GlyphModeNarrow` 設為 `VR = " │"`、`TR = "─┐"`、`BR = "─┘"`、`RT = "─┤"`、`CornerR = " □"`，`GlyphModeWide` 與 `GlyphModeASCII` 維持原雙欄字形）；驗證 `go test -race -count=1 ./internal/tui` 通過
- [x] 1.2 以 TDD 更新 `internal/tui/render_lobby.go`、`internal/tui/render_table.go` 與 `internal/tui/render_lobby_test.go`、`internal/tui/render_table_test.go`（大廳右外牆、打牌右外牆、中央牌河框右角與右框、右側子框右框全面改用 `VR`/`CornerR`/`TR`/`BR`/`RT`，補齊羅盤 `┌─X─┐`/`└─Y─┘` 與 20 欄計時鏡像對稱、牌河框左右花牌對稱及 `Wide`/`ASCII` 零回歸測試）；驗證 `go test -race -count=1 ./...` 通過

## 2. 預封存品質閘門與 5-Axes 審查

- [x] 2.1 執行完整品質閘門（`make check`、`make coverage-check` `>= 90.0%`、`GOWORK=off make check`、`GOWORK=off make coverage-check`、`openspec validate fix-narrow-box-symmetry`）並完成 5-axes 審查（Correctness / Readability / Architecture / Security / Performance）後回報

## Workflow follow-up

- 完成實作、品質閘門與審查後，同步至 `openspec/specs/tui/tile-rendering/spec.md` 與 `openspec/specs/tui/table-canvas/spec.md`，並封存 `fix-narrow-box-symmetry`。
