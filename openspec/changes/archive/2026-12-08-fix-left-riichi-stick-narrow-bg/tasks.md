# Tasks: 修正 Narrow UTF-8 上家立直棒前導空白紅底造成的雙紅條缺陷

## 1. 修復 Narrow UTF-8 上家立直棒渲染與迴歸測試（`internal/tui`）

- [x] 1.1 以 TDD 更新 `internal/tui/render_table_test.go` 的 `TestRenderTableCanvas_FourSeatRiichiSticksAndPersistentTing`（涵蓋 Narrow UTF-8 彩色與 `ColorLevelNone` 無色模式，斷言上家欄 6 為預設 `CellStyle{}` 空白、欄 7 為 `'▎'`＋`RiichiInvStyle()`，並維持 Wide CJK 與 Pure ASCII 行為），確認 RED 失敗後於 `internal/tui/render_seats.go` 新增 `drawLeftRiichiStick` 修復並執行 `make test-race` 通過

## 2. 品質閘門與規格驗證

- [x] 2.1 執行完整品質閘門：`make check`、`make coverage-check`、`GOWORK=off make check` 與 `openspec validate fix-left-riichi-stick-narrow-bg --strict` 全部通過
