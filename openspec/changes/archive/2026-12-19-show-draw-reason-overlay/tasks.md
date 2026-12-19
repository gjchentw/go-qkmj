# Tasks: `show-draw-reason-overlay`

- [x] 1. **RED：新增 5 種流局類型疊加標題測試**
  - 更新 `internal/tui/render_table_test.go` 既有 `OverlayDraw` 案例（明確設定 `HandEndExhausted`），並新增 table-driven 測試 `TestRenderTableCanvas_DrawOverlayReasons`，驗證 5 種流局原因及 `nil`/未知 fallback 標題。
  - 執行 `go test -run TestRenderTableCanvas_DrawOverlayReasons ./internal/tui` 確認呈現 RED。
- [x] 2. **GREEN：實作 `drawOverlayTitle` 並串接 `OverlayDraw`**
  - 於 `internal/tui/render_table.go` 新增 `drawOverlayTitle(settled *rules.HandSettledEvent) string`，並在 `renderHandOverlay` 的 `case OverlayDraw:` 使用之。
  - 執行 `make test-race` 確認通過。
- [x] 3. **品質閘門驗證**
  - 執行 `make check` 與 `GOWORK=off make check` 確認格式、vet、lint、覆蓋率（`>= 90%`）與架構邊界全數通過。
