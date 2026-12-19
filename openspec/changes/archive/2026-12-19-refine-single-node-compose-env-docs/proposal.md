# Proposal: 精煉單節點 Compose 部署範例與環境設定文件 (`refine-single-node-compose-env-docs`)

## Why

目前專案根目錄的 `compose.yaml` 同時混雜了單節點（`rqlite-1` + `qkmj`）與高可用叢集（`ha` profile 下的 `rqlite-2/3`、`qkmj-2/3`），且存在以下問題：
1. `qkmj` 服務仍使用本地 `Dockerfile` build，而非 CI/CD 已自動發佈的多架構 GHCR release image（`ghcr.io/gjchentw/go-qkmj:edge`），導致初次部署者需要本機編譯環境與較長的建置時間。
2. `rqlite` 使用浮動 major tag `rqlite/rqlite:8`，缺乏版本鎖定與可重現性；目前上游穩定版本為 `10.10.2`。
3. 環境變數直接內嵌於 `compose.yaml` 的 `environment` 區段，缺乏統一的 `.env.example` 範本與 `.gitignore` 保護，使用者容易誤將敏感憑證（如 `GEMINI_API_KEY`、`GRAFANA_CLOUD_API_TOKEN`）提交至版控。
4. `docs/deployment.md` 與 `README.md` 仍以舊版 `--profile ha` 與本地 build 為主軸，未清楚區分「預設單節點」與「選用監控／未來叢集擴展」。

## What Changes

1. **精煉 `compose.yaml` 為單節點範例**：
   - 僅保留 `rqlite-1`、`qkmj` 與選用 `alloy`（`profiles: ["monitoring"]`）。
   - 移除 `rqlite-2`、`rqlite-3`、`qkmj-2`、`qkmj-3` 及 `ha` profile 與 `rqlite2-data`、`rqlite3-data` volumes。明確宣告不再支援 `docker compose --profile ha`。
   - `qkmj` 改用 `image: ghcr.io/gjchentw/go-qkmj:edge` 並設定 `pull_policy: always`（移除 `build:`）。
   - `rqlite-1` 鎖定為 `image: rqlite/rqlite:10.10.2`。
   - 所有服務統一透過 `env_file: [{ path: .env, required: false }]` 注入環境變數，移除大量 inline `environment` 區塊。
2. **新增 `.env.example` 與更新 `.gitignore`**：
   - 將 `.env` 加入 `.gitignore`，避免敏感資訊誤提交。
   - 建立 `.env.example`，依功能分組（rqlite 單節點與註解的叢集範例、qkmj store/node/SSH/Web TLS/health/MOTD/AI、Grafana Alloy），明確區分 required 與 optional（optional 以註解保留）並保留有效預設值。
   - 指出程式碼與現有 compose 的不一致：`cmd/qkmj/main.go` 中 `QKMJ_MOTD_FILE` 預設為 `"motd.txt"`，而 `compose.yaml` 設為 `/motd.txt`（對應 `Dockerfile` `COPY motd.txt /motd.txt`）；`.env.example` 將保留 `/motd.txt` 並註明原因。
3. **清理 `deploy/alloy/config.alloy`**：
   - 移除註解掉的 `qkmj-2/3` 與 `rqlite-2/3` HA targets，維持單節點乾淨範本。
4. **更新部署文件（正體中文）**：
   - 更新 `docs/deployment.md`（及 `README.md` 快速開始、`docs/observability.md` 相關連結），清楚區分「預設單節點」與「選用監控／未來叢集擴展」，涵蓋 edge image、固定版本切換、rqlite 10.10.2、`.env` 建立、`/healthz` 檢查、Alloy 啟用與安全注意事項。

## Capabilities

### Modified Capabilities
- `adapter/node-runtime`：更新 `compose.yaml` 單節點編排契約（移除 `--profile ha`，改用 `edge` image、`rqlite:10.10.2`、`env_file` 與 `.env.example`）。
- `adapter/ci-cd`：更新 CI 容器編排驗證契約（不再驗證 `--profile ha`，改為驗證預設單節點與 `--profile monitoring`）。

## Impact

- **受影響檔案**：`compose.yaml`、`.env.example`（新增）、`.gitignore`、`deploy/alloy/config.alloy`、`docs/deployment.md`、`README.md`、`docs/observability.md`、`.github/workflows/ci.yml`（若 CI 有執行 `--profile ha` 驗證）。
- **既有使用者**：原先依賴 `docker compose --profile ha` 的使用者需參考 `docs/deployment.md` 的「未來擴展為多節點叢集」指引自行維護多節點 compose 覆寫檔。
- **In-Scope**：`compose.yaml` 單節點化、`.env.example`、`.gitignore`、Alloy 範本清理、部署文件更新、對應 OpenSpec delta specs。
- **Out-of-Scope**：不修改 Go 程式碼（`cmd/qkmj`、`internal/*`）、不修改 `Dockerfile`、不實作自動叢集編排腳本、不修改 `openspec/specs/` 主規格（待 apply 後 archive 同步）。

## Open Questions

無未決問題。已透過 `/grill-me` 確認兩項設計決策：
1. `env_file` 採用 `required: false`，確保未建立 `.env` 也能以預設值啟動單節點。
2. 清理 `deploy/alloy/config.alloy` 的 HA targets 註解，並將 `docs/deployment.md` 改寫為「預設單節點 + 未來叢集擴展說明」。
