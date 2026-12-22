# Design

## Context

`web/frontend/src/style.css` 中 `.cmd-popover` 原本設定為 `300px` 雙欄卡片，造成過寬且在窄螢幕（`<= 480px`）切單欄時仍撐滿 `300px`。

## Decisions

### 1. 精簡單欄橫向列表（方案 A）
- `.cmd-popover`：
  - `width: max-content; min-width: 164px; max-width: calc(100vw - 16px);`
  - `max-height: min(76vh, 460px);`（13 個單行項目加上 3 個分組標題總高度約 `400px`，在大多數桌面視窗內可一次看完全部指令不需捲動）
  - `padding: 6px;`
- `.cmd-group + .cmd-group`：`margin-top: 6px; padding-top: 6px;`
- `.cmd-grid`：改為單欄 `display: flex; flex-direction: column; gap: 2px;`
- `.cmd-item`：
  - `display: flex; flex-direction: row; align-items: center; justify-content: space-between; gap: 16px; width: 100%;`
  - `padding: 5px 8px; border: 1px solid transparent; background: transparent; border-radius: 5px;`
  - Hover 時顯示 `background: var(--bg-surface-hover); border-color: var(--border-subtle);` 呈現原生下拉選單的俐落質感。
  - `white-space: nowrap;` 確保指令與中文說明皆不折行。
- 觸控裝置（`@media (pointer: coarse), (hover: none)`）：略微放大 `.cmd-item` 垂直內距（`padding: 7px 9px`）以維持舒適觸控高度。
- 移除 `@media (max-width: 480px)` 中冗餘的 `.cmd-grid { grid-template-columns: 1fr; }`。

## Risks / Trade-offs

- 無：純 CSS 版面微調，對鍵盤操作、Escape 關閉與指令送出無任何影響。
