# Design

## Context

`web/frontend` 採 Source-Only 策略並由 Dependabot 每週追蹤 `npm` 套件更新。TypeScript 7 與 Vite 8 的主版本升級觸發了兩個與業務邏輯無關的相容性問題：
1. TypeScript 7 預設啟用更嚴格的 `noUncheckedSideEffectImports`（`TS2882`），且更新了 `HTMLElement.hidden` 型別定義。
2. Vite 8 在 HTML 輸出階段對 `<style>` 的格式化／壓縮行為改變，使 Go 測試中精準字串比對 `strings.Contains(rootDoc, "background-color: #000000;")` 失效。

## Decisions

### 1. 補齊 Vite 客戶端型別宣告
新增 `web/frontend/src/vite-env.d.ts`：
```ts
/// <reference types="vite/client" />
```
此為 Vite 官方建議做法，同時覆蓋 `.css` 與其他靜態資產 side-effect import。

### 2. 明確轉型 `HTMLElement.hidden`
在 `web/frontend/src/main.ts` 第 477 行使用 `Boolean(cmdPopover.hidden)`，與同檔第 480、485 行的 `!cmdPopover.hidden` 邏輯語意完全一致。

### 3. 穩健的背景色測試斷言
在 `internal/adapter/web/gateway_test.go` 中使用 `regexp.MustCompile("(?i)background-color\\s*:\\s*#000(?:000)?\\b")` 檢查回傳 HTML 含純黑背景設定，不再綁死特定空白與 3/6 碼 hex 排版。
若實測 Vite 8 是將 `<style>` 外提至 `.css` 檔而非縮寫，則在 `web/frontend/index.html` 的 `<html>` 或 `<body>` 維持防閃白內聯樣式（由 `apply` 階段以實際 `vite 8` 建置產物驗證）。

## Risks / Trade-offs

- 無：皆為最小化且符合 TypeScript / Vite 官方規範的修正，對執行期行為零影響。
