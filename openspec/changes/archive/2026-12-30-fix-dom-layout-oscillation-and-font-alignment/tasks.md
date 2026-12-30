# Tasks

## 1. 固定格線字級收斂器與字寬快取重置輔助函式（TDD）

- [x] 1.1 於 `web/frontend/package.json` 新增 `"test": "node --test test/*.test.ts"`，並先於 `web/frontend/test/layout.test.ts` 撰寫失敗測試（RED）：涵蓋 `computeFixedGridLayout` 基本行為、`createFontSizeStabilizer` 在 `N ↔ N+1` 量化震盪時鎖定較小字級並停止排程、視窗尺寸變動或 `reset()` 後重新收斂、最大收斂次數保護，以及 `invalidateDomFontMetrics` 觸發 `fontFamily` 切換再還原並呼叫 `refresh`
- [x] 1.2 於 `web/frontend/src/layout.ts` 實作 `createFontSizeStabilizer` 與 `invalidateDomFontMetrics`（純函式／可注入測試介面），執行 `npm --prefix web/frontend test` 驗證全數單元測試轉綠（GREEN）

## 2. 整合至 `web/frontend/src/main.ts` 並驗證建置與 Go 測試

- [x] 2.1 更新 `web/frontend/src/main.ts`：
  - `waitForFonts()` 傳入包含盒線、方塊與核心大廳／牌桌中文字元之預載樣本字串（Regular 400 與 Bold 700）。
  - `applyLayout()` 整合 `createFontSizeStabilizer`，同視窗尺寸下已鎖定或偵測震盪時不再排程 `scheduleLayout()`，並在鎖定切換至較小字級時即時重測 `measureScreenSize` 與套用 `computeDownscaleFactor`。
  - `document.fonts` `loadingdone` 改為檢查 `fontfaces` 並以防抖（60ms）呼叫 `invalidateDomFontMetrics(term, cfg.fontFamily)`、重置收斂器與排程一次排版。
- [x] 2.2 執行 `npm --prefix web/frontend test`、`npm --prefix web/frontend run build` 與 `make test-race`，確認 TypeScript 型別檢查、前端單元測試、Vite 建置與全套 Go `-race` 測試皆通過

## 3. 整合驗證與封存前檢查

- [x] 3.1 執行 `make check` 與 `GOWORK=off make check`，確認格式、靜態檢查、lint 與測試覆蓋率（含 `-race`）皆全數通過
- [x] 3.2 針對完整 `git diff` 執行五軸程式碼審查（Correctness、Readability、Architecture、Security、Performance）並解決所有 Critical／High 發現

## Workflow follow-up

- 審查與驗證全數通過後執行 `openspec archive fix-dom-layout-oscillation-and-font-alignment --yes` 封存並同步主規格。
