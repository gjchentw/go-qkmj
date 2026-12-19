# Proposal: 依實際流局類型顯示對應流局標題 (`show-draw-reason-overlay`)

## Why

目前 `internal/tui/render_table.go` 在 `OverlayDraw` 狀態下（`renderHandOverlay`）無條件寫死顯示 `"海 底 流 局"`，未讀取 `state.Settled.Reason`。然而 `internal/rules` 與 `internal/table` 實際支援五種和局結束原因：
1. `HandEndExhausted`（海底流局）
2. `HandEndFourWinds`（四風連和）
3. `HandEndFourKongs`（四槓流局）
4. `HandEndTripleRon`（一炮三響）
5. `HandEndNineTerminals`（九么九和）

當發生非海底流局（例如四風連和或一炮三響）時，畫面仍顯示「海 底 流 局」，容易誤導玩家。

## What Changes

1. **依 `HandEndReason` 映射四字對稱流局標題（`internal/tui/render_table.go`）**：
   - 新增純函式 `drawOverlayTitle(settled *rules.HandSettledEvent) string`，依 `Reason` 回傳：
     - `HandEndExhausted` → `"海 底 流 局"`
     - `HandEndFourWinds` → `"四 風 連 和"`
     - `HandEndFourKongs` → `"四 槓 流 局"`
     - `HandEndTripleRon` → `"一 炮 三 響"`
     - `HandEndNineTerminals` → `"九 么 九 和"`
     - 其他／`Settled == nil` → `"和 局 流 局"`
   - 於 `renderHandOverlay` 的 `case OverlayDraw:` 呼叫 `drawOverlayTitle(state.Settled)` 並維持列 8、欄 24 置中粗體渲染，不新增其他文字。
2. **新增完整單元測試（`internal/tui/render_table_test.go`）**：
   - 覆蓋所有 5 種流局原因與未知／`nil` fallback，並確保寬度與雙寬字元對齊無誤。

## Capabilities

### Modified Capabilities
- `tui/table-canvas`：更新「局末疊加畫面（胡牌台型、金額統計、海底流局）與視窗尺寸自適應」規格，要求 `OverlayDraw` 依五種流局類型顯示對應四字對稱標題。

## Impact

- **受影響檔案**：`internal/tui/render_table.go`、`internal/tui/render_table_test.go`。
- **In-Scope**：僅調整 `OverlayDraw` 的標題文字映射與對應測試。
- **Out-of-Scope**：不新增額外文字／統計列於 `OverlayDraw`、不改動 `internal/rules` 或 `internal/table` 事件結構。
