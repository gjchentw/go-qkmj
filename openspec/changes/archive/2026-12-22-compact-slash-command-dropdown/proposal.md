# Proposal

## Why

目前客製 Web 前端的 Slash Command 下拉選單（`.cmd-popover`）寬度固定為 `300px` 且採雙欄卡片排版（手機端切換為單欄時仍維持 `300px`），相較實際最長指令（`/delbot` + `請出電腦`）過寬，視覺上留白過多且容易遮擋終端畫面。

## What Changes

- 將 `.cmd-popover` 改為**精簡單欄下拉選單**（方案 A）：
  - 寬度由 `min(300px, calc(100vw - 20px))` 改為自適應內容寬度（`width: max-content; min-width: 164px; max-width: calc(100vw - 16px)`），實際呈現約 `165px–180px`。
  - `.cmd-grid` 統一改為單欄垂直清單（`display: flex; flex-direction: column; gap: 2px`），移除 `max-width: 480px` 下不再需要的覆寫規則。
  - `.cmd-item` 改為單行橫向左右對齊（`flex-direction: row; align-items: center; justify-content: space-between; gap: 14px`）：左側顯示等寬字體指令、右側顯示精簡中文說明，移除多餘外框改以清爽的 hover 底色與圓角呈現。

## Capabilities

### New Capabilities
（無）

### Modified Capabilities
（無；指令分組、文字與 `autoSubmit` 互動行為維持不變，僅精簡下拉選單版面寬度與樣式。`.openspec.yaml` 已設定 `skip_specs: true`。）

## Impact

- 修改：`web/frontend/src/style.css`。
- 不影響：Go 程式碼、`commands.ts` 邏輯與任何既有測試。
