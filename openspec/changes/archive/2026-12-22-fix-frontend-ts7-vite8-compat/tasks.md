# Tasks

## 1. TypeScript 7 相容性修正

- [x] 1.1 新增 `web/frontend/src/vite-env.d.ts`（`/// <reference types="vite/client" />`），解決 CSS side-effect import 之 `TS2882`。
- [x] 1.2 修改 `web/frontend/src/main.ts:477` 為 `setCmdMenuOpen(Boolean(cmdPopover.hidden))`，解決 `TS2345`。

## 2. Vite 8 測試斷言修正

- [x] 2.1 修改 `internal/adapter/web/gateway_test.go` 之 `TestGateway_DefaultUIConfigAndRootDistConsistency`，將精準字串比對 `"background-color: #000000;"` 改為穩健的 regex 比對 `(?i)background-color\s*:\s*#000(?:000)?\b`（並保留 `#000000` 防閃白語意驗證）。

## 3. 驗證與 Pre-Archive Gate

- [x] 3.1 執行 `make web-build` 與 `make check && GOWORK=off make check`，確認 TypeScript 型別檢查、Vite 建置與全部 Go 測試／覆蓋率皆通過。
