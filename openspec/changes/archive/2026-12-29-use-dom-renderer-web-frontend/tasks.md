# Tasks

## 1. Web Gateway 預設 DOM 渲染器組態（Go TDD）

- [x] 1.1 先於 `internal/adapter/web/gateway_test.go` 的 `testInjectedUI` 補上 `Renderer` 欄位與 `TestGateway_DefaultUIConfigAndRootDistConsistency` 斷言（預期預設注入 `renderer: "dom"`），驗證測試先紅（RED），再更新 `internal/adapter/web/gateway.go` 的 `defaultUIConfig()` 設定 `Renderer: kittyd.RendererDOM`，並以 `go test -race ./...` 驗證全套測試轉綠（GREEN）
- [x] 1.2 於 `internal/adapter/web/gateway_test.go`（或 `frontend_fs_test.go`）新增前端資產回歸測試，驗證內嵌前端建置產物不含 `WebglAddon`／`getContext("webgl2")` 呼叫且 `#kittyd-config` 預設輸出 `"dom"`，確認移除 WebGL 前先失敗（RED）

## 2. Web 前端移除 `@xterm/addon-webgl` 並全面使用 DOM 渲染器

- [x] 2.1 自 `web/frontend/package.json` 移除 `@xterm/addon-webgl` 並執行 `npm install`（於 `web/frontend/`）同步更新 `web/frontend/package-lock.json`，確認 `package.json` 與 `package-lock.json` 皆無 `@xterm/addon-webgl` 殘留
- [x] 2.2 更新 `web/frontend/src/main.ts` 與 `web/frontend/src/screenshot.ts`：移除 `WebglAddon` 匯入、`attachWebglWithFallback` 與 `RendererMode`／`renderer` 組態處理，將 `applyLayout()` 與 `document.fonts` `loadingdone` 的重繪改為 `term.refresh(0, Math.max(0, term.rows - 1))`，並更新 `screenshot.ts` 相關註解；執行 `npm run build` 確認 TypeScript 型別檢查與 Vite 建置通過
- [x] 2.3 移除 `web/frontend/src/style.css` 中 `body.mode-fixed #terminal-wrap` 的無條件 `will-change: transform;`，重新執行 `npm run build` 並確認任務 1.2 新增的前端資產測試與 `go test -race ./...` 全部轉綠（GREEN）

## 3. 整合驗證與封存前檢查

- [x] 3.1 執行完整驗證閘門 `make check` 與 `GOWORK=off make check`，確認格式、靜態檢查、lint 與測試覆蓋率（含 `-race`）皆全數通過
- [x] 3.2 針對完整 `git diff` 執行五軸程式碼審查（Correctness、Readability、Architecture、Security、Performance）並解決所有 Critical／High 發現

## Workflow follow-up

- 審查與驗證全數通過後執行 `openspec archive use-dom-renderer-web-frontend --yes` 封存並同步主規格。
