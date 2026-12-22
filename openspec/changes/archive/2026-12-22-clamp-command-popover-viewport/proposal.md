# Proposal

## Why

目前客製 Web 前端的 Slash Command 下拉選單（`.cmd-popover`）以 `position: absolute; right: 0` 錨定在「指令」按鈕右緣。由於「指令」按鈕位於工具列右側群組的最左邊，在手機窄螢幕上往左展開約 175px 會直接超出螢幕左緣被裁切。

## What Changes

- 將 `.cmd-popover` 改為 `position: fixed`，並於開啟選單及視窗尺寸／方向變更時，依據「指令」按鈕的 `getBoundingClientRect()` 動態定位於按鈕正下方。
- 水平定位優先對齊按鈕左緣，並將 `left` 夾在 `[8px, viewportWidth - menuWidth - 8px]` 安全區間內，確保任何螢幕寬度、橫直向或工具列按鈕組合下皆不超出左右螢幕邊界。

## Capabilities

### New Capabilities
（無）

### Modified Capabilities
（無；純前端下拉選單視窗邊界定位修正，指令選單功能契約維持不變。`.openspec.yaml` 已設定 `skip_specs: true`。）

## Impact

- 修改：`web/frontend/src/style.css`、`web/frontend/src/main.ts`。
- 不影響：Go 程式碼、`commands.ts` 內容與既有測試。
