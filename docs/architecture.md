# 系統架構與開發者指南（Architecture & Developer Guide）

[← 返回首頁](../README.md) | [QKMJ 發展史](history.md) | [玩家手冊](player-guide.md) | [維運部署](deployment.md)

這份文件說明 `go-qkmj` 的系統分層、併發模型、公平性隔離、終端渲染管線、AI 玩家架構與開發流程。

---

## 一、從 1994 時代取捨到現代環境演進

1994 年 11 月，原版 QKMJ 誕生於台灣學術網路（TANet）剛起步的校園工作站環境。面對當時極度稀缺的主機算力與頻寬，原作者做出了極具洞見的**時代取捨**：以桌長用戶端主持牌局並轉送同桌訊息、以自行修改的 `ncurses` 在 Big5 終端繪製全螢幕彩色牌桌、並以預編譯執行檔支援十餘種 Unix 平台（詳見 [docs/history.md](history.md)）。

三十多年後，網路頻寬、雲端運算、UTF-8 終端與瀏覽器生態已徹底改觀。`go-qkmj` 並不是以事後眼光否定當年的設計，而是針對 2020 年代的執行環境進行對應演進：

| 面向 | 1994—2000s 校園工作站時代的取捨 | `go-qkmj` 針對現代環境的演進 |
|---|---|---|
| **牌局主持** | 桌長用戶端主持與轉送，大幅減輕校園主機負載 | 伺服器端單一擁有者 `Table Actor` 主持，消除桌長網路延遲對全桌的影響 |
| **資訊安全與公平性** | 隱藏牌面由用戶端保管（當年亦曾衍生 `/monitor` 與 `/query` 等社群修補議題） | 伺服器端強制執行 `Hidden Info Projection`，用戶端與 AI 均只收到自身視角事件 |
| **終端與編碼** | Big5 編碼、預編譯執行檔、`a.out → ELF → amd64` 相容層 | 零 CGO Go 靜態編譯、原生 UTF-8 Server-Side TUI，支援 SSH、瀏覽器與 BBS WSS Telnet |
| **站點擴充** | 單一主站客滿時另開 port 7002 分流 | 獨立節點水平擴展 + 1–3 節點 `rqlite` Raft HA 語意原子儲存 |
| **跨世代延續** | 1994 年尚未有成熟開源協作文化 | AGPL-3.0 開放原始碼 + OpenSpec-Led Go TDD 規格與測試保護網 |

---

## 二、嚴格單向分層架構

`go-qkmj` 強制執行單向依賴邊界（並由 `cmd/qkmj/arch_test.go` 在測試期自動檢查，禁止任何反向依賴）：

```mermaid
flowchart TB
    CMD["cmd/qkmj<br/>(組裝、CLI、生命週期)"]
    SSH["internal/adapter/ssh<br/>(wish/v2)"]
    WEB["internal/adapter/web<br/>(gin + go-kittyd + VT100)"]
    TUI["internal/tui<br/>(bubbletea/v2 + lipgloss/v2)"]
    BOT["internal/bot<br/>(Gemini Decision 2 + Flash)"]
    LOBBY["internal/lobby<br/>(Lobby Actor)"]
    TABLE["internal/table<br/>(Table Actor)"]
    STORE["internal/store<br/>(SQLite / rqlite)"]
    RULES["internal/rules<br/>(純函式 + 純 FSM)"]

    CMD --> SSH
    CMD --> WEB
    CMD --> TUI
    CMD --> BOT
    CMD --> LOBBY
    CMD --> STORE

    SSH --> TUI
    WEB --> TUI
    TUI --> LOBBY
    BOT --> TABLE
    LOBBY --> TABLE
    LOBBY --> STORE
    TABLE --> RULES
```

### 各層核心不變量

1. **`internal/rules`（純規則與狀態機層）**
   - 僅包含純函式與確定性 FSM：禁止 goroutine、channel、I/O、全域狀態與 wall-clock／全域亂數（洗牌必須注入 `rand.Source`）。
   - 負責牌型拆解、聽牌／進張計算、吃碰槓胡仲裁、過水、立直、台數結算與五級 VIP 計算。
2. **`internal/table` 與 `internal/lobby`（單一擁有者 Actor 層）**
   - 採明確依賴注入，禁止套件層級單例（無 `GlobalLobby`），亦不得匯入任何網路或 UI 框架（`gin`、`go-kittyd`、`wish`、`bubbletea`）。
   - 每個牌桌由單一 Actor goroutine 串行處理指令與狀態轉換，天然消除資料競態。
3. **`internal/store`（語意原子儲存層）**
   - 僅暴露高階語意原子操作（如帳號建立、偏好更新、單局結算 `SettleHand`），絕不外洩 `*sql.Tx` 給業務層，使本機純 Go SQLite（`modernc.org/sqlite`）與分散式 `rqlite` 原子批次交易完全相容。
4. **`internal/tui`（Server-Side TUI 層）**
   - 基於 Charm v2（`bubbletea/v2` + `lipgloss/v2`），透過強型別 Command 與視角過濾 Event 與核心層溝通。
   - 採用全形正體中文牌面（`一萬`、`紅中`）與 Unicode 框線字元，所有欄寬均依實際顯示寬度（display width）計算，不使用易在各終端錯位的麻將 Emoji（`U+1F000+`）。
5. **`internal/adapter/ssh` 與 `internal/adapter/web`（薄終端適配層）**
   - 負責連線升級、尺寸同步、背壓保護與生命週期回收，不包含任何遊戲業務邏輯。

---

## 三、公平性與隱藏資訊隔離（Hidden Info Projection）

在伺服器端 `Table Actor` 內，所有狀態廣播都必須經過**視角過濾投影**：

- 牌牆剩餘順序、其他三家暗牌、他家暗槓牌面、以及他家是否觸發吃／碰／槓／胡提示，在規則允許公開前**絕不寫入**任何送往玩家（包含桌長與 AI 玩家）的事件結構中。
- `internal/bot` 的 AI 玩家實作與人類完全相同的 `Player` 介面，僅能讀取自己的視角事件與公開牌河／副露資訊，無法存取 `Table` 內部欄位。

---

## 四、Web 閘道 Subprotocol 分流與純 VT100 渲染管線

瀏覽器 `xterm.js` 與台灣 BBS WSS Telnet 客戶端（Waterball、PttChrome、PCMan）對字元寬度與 ANSI CSI 的支援差異極大。`internal/adapter/web` 透過 `go-kittyd` 的 `SessionFactoryWithInfo` 於 WebSocket 握手後分流：

```mermaid
flowchart LR
    WS["WSS 連線升級"] --> Check{"Subprotocol == 'telnet'?"}
    Check -->|"否 (內建瀏覽器 xterm.js)"| XTerm["GlyphModeNarrow + TrueColor<br/>bubbletea/v2 原生渲染器"]
    Check -->|"是 (BBS WSS Telnet)"| Telnet["主動排入初始 IAC 協商<br/>鎖定 GlyphModeWide + ColorLevel16<br/>tea.WithoutRenderer() + telnetVT100Model<br/>輸出 0xFF 跳脫 & 輸入 CR-NUL 正規化"]
```

- **為何在 Telnet 模式使用純 VT100 逐列 Diff？**
  - 台灣 BBS 客戶端將 East Asian Ambiguous 框線字元（`─│┌┐╭╮█▉▇`）繪製為 2 欄全形，而通用終端 diff 引擎以 1 欄計算行內局部重繪，會造成游標與右側欄偏移。
  - `telnetVT100Model` 搭配 `tea.WithoutRenderer()`，每幀比對 24 列差異並永遠從第 1 欄整列輸出 `\x1b[<row>;1H<line>\x1b[0m\x1b[K`，再送出由 `GlyphModeWide` 精算之硬體游標 `\x1b[<y+1>;<x+1>H`，徹底消除局部重繪漂移，且零進階 CSI（無 `CHA`／`VPA`／`ECH`／`?2026h`／`?2027h`／`?1049h`）。

---

## 五、AI 玩家雙模型架構與人類原創省思

`internal/bot` 採「決策」與「閒聊」解耦的雙模型管線：

```mermaid
sequenceDiagram
    participant Table as Table Actor
    participant Bot as AI Player (Player 介面)
    participant Dec as Gemini Decision 2<br/>(Decisions API)
    participant Chat as Gemini 3.8 Flash<br/>(GenerateContent)

    Table->>Bot: 視角過濾後事件 (摸牌 / 吃碰槓胡提示)
    Bot->>Dec: 共享輸入單次多題評分 (攻守 / 牌效 / 大牌潛力)
    Dec-->>Bot: 動作與信心分數 (逾時則降級至確定性啟發式備案)
    Bot->>Table: 提交合法 PlayerAction
    Note over Bot,Chat: 進張順暢 / 吃碰 / 結算觸發心情波動（非同步，不阻塞出牌）
    Bot--)Chat: 精簡人設 + 牌局心情狀態
    Chat--)Table: 發送簡短自然牌桌閒聊
```

- **容錯設計**：任何外部 API 逾時或失敗皆自動退回純本機啟發式出牌策略，不影響牌局進行。
- **定位與界線**：AI 降低了現代跨平台移植與無人開桌時的陪打門檻；然而，支撐這張文字牌桌三十年的靈魂——在 80×24 有限畫面裡凝縮整張台灣麻將的空間構圖與遊戲節奏——依然是 1994 年原創者無可取代的人類品味。

---

## 六、本機開發與驗證流程

本專案採 **OpenSpec-Led Go TDD** 流程（詳見 [CONTRIBUTING.md](../CONTRIBUTING.md) 與 [AGENTS.md](../AGENTS.md)）：

```bash
make test             # 快速單元測試
make test-race        # 完整競態偵測測試（每次 TDD GREEN 必跑）
make test-coverage    # 產生覆蓋率報告與函式摘要
make coverage-check   # 驗證總覆蓋率 >= 90%
make lint             # 執行 golangci-lint (.golangci.yml)
make check            # 完整品質閘門（fmt-check + vet + lint + test-coverage）
GOWORK=off make check # 驗證脫離本機 go.work 仍可獨立建置與通過
```
