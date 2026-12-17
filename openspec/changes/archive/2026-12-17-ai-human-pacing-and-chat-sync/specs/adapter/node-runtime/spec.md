# Delta Spec: adapter/node-runtime

## ADDED Requirements

### Requirement: AI 思考節奏倍率組態（--bot-think-scale / QKMJ_BOT_THINK_SCALE）
`cmd/qkmj` SHALL 提供 `--bot-think-scale` 命令列旗標與 `QKMJ_BOT_THINK_SCALE` 環境變數（旗標優先於環境變數，預設 `1.0`，合法區間 `0..3.0`），並於 `parseConfig` 階段拒絕非數字、負數、大於 `3.0`、`NaN` 或 `Inf` 之無效值。此倍率 MUST 透過 `bot.WithPoolBotOptions(bot.WithThinkScale(cfg.botThinkScale))` 透傳至伺服器 `NewGooglePool` 與 `--local-tui` 離線 AI 帳號池，並於啟動日誌與 `docs/deployment.md` 清楚記錄。

#### Scenario: 解析預設值、環境變數與命令列旗標優先序並拒絕無效倍率
- **WHEN** `parseConfig` 分別以（1）未設定、（2）`QKMJ_BOT_THINK_SCALE=0.5`、（3）`QKMJ_BOT_THINK_SCALE=0.5` 搭配 `--bot-think-scale=1.5`、（4）`--bot-think-scale=0`、（5）無效值（`-0.1`、`3.1`、`NaN`、`abc`）解析組態
- **THEN** （1）生效為 `1.0`、（2）為 `0.5`、（3）為 `1.5`、（4）為 `0.0`；（5）皆於 `parseConfig` 立即回傳錯誤中止啟動
