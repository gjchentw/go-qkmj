# Delta for adapter/ci-cd

## MODIFIED Requirements

### Requirement: CI 容器映像與 Compose 編排驗證
CI 工作流程 SHALL 在每次 PR 與 `main` 推送時驗證容器化交付設定：在不推送映像至遠端登錄檔的前提下，使用 Docker Buildx 執行 `Dockerfile` 建置乾跑驗證，並以 `docker compose config --quiet` 驗證預設單節點設定與 `--profile monitoring` 設定檔語法正確（不再驗證已移除的 `--profile ha`）。

#### Scenario: PR 修改 Dockerfile 或 compose.yaml 後觸發驗證
- **WHEN** PR 修改了 `Dockerfile`、`compose.yaml` 或 Go 原始碼
- **THEN** CI 工作流程 SHALL 驗證 `Dockerfile` 可成功完成靜態建置且不執行 `push`，同時驗證 `compose.yaml`（預設與 `monitoring` profile）皆通過語法解析
