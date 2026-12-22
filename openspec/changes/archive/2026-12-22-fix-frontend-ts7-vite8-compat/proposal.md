# Proposal

## Why

Dependabot 自動開立的前端升級 PR #7（`vite 7.3.8 → 8.4.4`）與 PR #10（`typescript 5.9.3 → 7.1.2`）在 CI 失敗：
- **PR #10（TypeScript 7.1.2）**：嚴格的 `side-effect import` 檢查找不到 CSS 宣告（`TS2882`），以及新版 DOM 型別讓 `HTMLElement.hidden` 為 `boolean | string`，導致 `setCmdMenuOpen(cmdPopover.hidden)` 回報 `TS2345`。
- **PR #7（Vite 8.4.4）**：建置後的 `index.html` 內聯樣式經 Vite 8 壓縮/正規化（如去除空白或縮寫色碼），導致 `internal/adapter/web/gateway_test.go:640` 的精準字串比對 `"background-color: #000000;"` 失敗。

## What Changes

- 新增 `web/frontend/src/vite-env.d.ts`（`/// <reference types="vite/client" />`），提供 CSS 與 Vite 資產 side-effect import 型別宣告以通過 TypeScript 7。
- 修正 `web/frontend/src/main.ts` 第 477 行，將 `setCmdMenuOpen(cmdPopover.hidden)` 明確轉型為 `setCmdMenuOpen(Boolean(cmdPopover.hidden))`，並確保所有 `hidden` 相關參數型別相容 TypeScript 7 DOM 型別。
- 調整 `internal/adapter/web/gateway_test.go` 中 `TestGateway_DefaultUIConfigAndRootDistConsistency` 的背景色斷言，改以不依賴空白格式與 3/6 碼 hex 差異的正規表示式（`(?i)background-color\s*:\s*#000(?:000)?\b`）驗證純黑背景樣式；若 Vite 8 移除或外提該內聯樣式，則同步在 `index.html` 保持純黑 `style` 屬性（`<body class="mode-fixed" style="background-color:#000000">` 或等同屬性）避免載入閃白。

## Capabilities

### New Capabilities
（無）

### Modified Capabilities
（無；純前端工具鏈相容性與測試斷言強化，不改變任何對外契約或使用者行為。`.openspec.yaml` 已設定 `skip_specs: true`。）

## Impact

- 新增：`web/frontend/src/vite-env.d.ts`。
- 修改：`web/frontend/src/main.ts`、`internal/adapter/web/gateway_test.go`。
- 預期效果：PR #7（`vite 8.4.4`）與 PR #10（`typescript 7.1.2`）在 rebase/重跑 CI 後可全綠通過。
