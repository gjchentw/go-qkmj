# Design

## Context

`web/frontend/index.html` 中「指令」按鈕（`#btn-commands`）右側還有「複製」、「下載」、「全螢幕」按鈕，使其在手機直向螢幕上位於水平中段偏左。原本 `.cmd-popover` 使用 `position: absolute; right: 0` 往左展開，導致左緣為負值而超出螢幕。

## Decisions

### 1. `position: fixed` + 視窗邊界 Clamp（方案 A）
- CSS（`web/frontend/src/style.css`）：
  - `.cmd-popover` 改為 `position: fixed; top: 0; left: 0;`（移除 `right: 0`），保留 `width: max-content; min-width: 164px; max-width: calc(100vw - 16px);`。
- TypeScript（`web/frontend/src/main.ts`）：
  - 新增 `positionCmdPopover()`：
    1. 取得 `btnRect = cmdBtn.getBoundingClientRect()`、`menuRect = cmdPopover.getBoundingClientRect()` 與可視寬度 `vw = window.visualViewport?.width ?? window.innerWidth`。
    2. 垂直位置：`top = Math.round(btnRect.bottom + 6)`，並動態計算可用高度 `maxHeight = Math.max(120, Math.floor((window.visualViewport?.height ?? window.innerHeight) - top - 8))` 避免手機高度不足時超出底部。
    3. 水平位置：預設對齊按鈕左緣 `desiredLeft = btnRect.left`，並夾在 `[8, Math.max(8, vw - menuRect.width - 8)]`。
  - 在 `setCmdMenuOpen(true)`（先 `cmdPopover.hidden = false` 再量測並定位）以及 `resize` / `orientationchange` / `visualViewport.resize` 時若選單開啟中則重新呼叫 `positionCmdPopover()`。

## Risks / Trade-offs

- 無：純前端 DOM 座標計算，零外部依賴，且對桌面與手機所有斷點皆有效。
