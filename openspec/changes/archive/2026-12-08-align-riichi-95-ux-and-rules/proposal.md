# Proposal: 對齊 QKMJ 0.95 立直／宣告聽牌視覺、自動摸打與規則邊界

## Why

舊版 `qkmj` 基線規格（commit `07ee6f8`）已透過 `0.95p3`–`0.95p6` 執行檔反組譯與實機快照補齊了完整的「聽牌宣告（立直）」規則與介面契約。相較之下，`go-qkmj` 目前雖已具備基礎公平版立直的規則判斷與計台，但仍缺少最核心的 0.95 體感與視覺回饋：畫面上看不到任何立直棒、動作列仍為 5 項導致「聽」被擠進右下子框、立直後仍須手動摸切而無系統自動摸打、未對齊吃碰後宣告與過水邊界規則，且缺少宣告與相公訊息提示。

本次變更在堅守 `go-qkmj` 既有公平版隱藏資訊隔離不變量（立直不揭露他家暗手）與預先聽牌提示的前提下，完整補齊 0.95 版立直的視覺呈現、系統自動摸打與規則細節。

## What Changes

- **規則引擎（`internal/rules`）**：
  - 放寬宣告聽牌時機以還原 0.95 程式行為：未立直且**非過水**之玩家於摸牌後或**吃／碰之後**，只要暗手存在可聽牌棄牌即可宣告聽牌（維持預先提示 `CanRiichi` + `RiichiDiscardTiles`，不揭露他家暗手）；結算層維持僅門清（含暗槓）計「立直 1 台」（首輪未中斷計「天聽 8 台」），副露宣告不計立直台。
  - 對齊 0.95 過水邊界（D11 / D12）：過水中禁止宣告聽牌；一般（非立直）過水於下次摸或補進任一張非花牌時該張不提供自摸，隨後立即解除過水；已宣告聽牌者一旦放棄胡牌則維持永久相公至本局結束。
  - 對齊 0.95 胡牌台型顯示順序（D13）：`立直`／`天聽` 排在所有一般台型之後、`連Ｎ拉Ｎ` 之前（`連Ｎ拉Ｎ` 置於清單最末）。
- **牌桌執行期（`internal/table`）**：
  - 實作已宣告聽牌玩家之**系統自動摸打**（符合 0.95 D10：純規則狀態機不變，由 Table Actor 代送 `ActionDraw` 與 `ActionDiscard`）：輪到已宣告聽牌座位時自動摸牌、自動補花、非胡牌或相公時自動切出剛摸進之牌，僅在可自摸或他家放槍／搶槓可胡時暫停詢問；若放棄自摸，Table Actor 立即接手自動切出該張牌。
  - 新增建構期 Functional Option `WithAutoPlayDelay(time.Duration)`（預設 `250ms`，測試可注入 `0`），以非阻塞 Actor 計時器驅動摸打節奏，確保聊天、`/kick`、斷線與 `Close()` 零阻塞且零 goroutine 洩漏。
  - 抑制對已宣告聽牌座位派送 `DrawPromptEvent`，並拒絕已宣告聽牌座位重複手動送出 `ActionDraw`／`ActionDiscard`。
- **終端介面（`internal/tui`）**：
  - **BREAKING（動作列排版）**：右欄動作列由 5 項（`col=60+3i`）左移一欄為 6 項（`col=59+3i`，欄 59–75）：`0  1  2  3  4  5`／`無 吃 碰 杠 胡 聽`，其中「聽」具備常態、可用反白、已宣告常駐反白三種狀態；首輪「6九」（九么九和）獨立留於列 15–17 右下子框。
  - 新增四家紅色立直棒渲染（自家 `(15, 12+2*(16-n+i))` 取代 `A..P` 且 `(15, 45)` 固定留 `A`、下家 `(17-(16-n+i), 50)`、對家 `(2, 44-2*(16-n+i))`、上家 `(16-n+i, 6)`），於 `GlyphSet` 支援 Narrow UTF-8（雙欄配對鏡像對稱）、Wide CJK 與 Pure ASCII 三模式，並於無色模式提供反白／粗體後備。
  - 已宣告聽牌玩家端不顯示「摸牌」徽章、不進入手動選牌出牌狀態，並於訊息區顯示公開宣告聽牌／天聽通知與私有過水／相公提示。
- **AI 機器人協調（`internal/bot`）**：
  - 已宣告聽牌後不再與 Table Actor 競態送出手動摸牌或棄牌（僅回應自摸與放槍／搶槓胡牌詢問），且本機啟發式策略僅在門清狀態才主動宣告立直（避免副露後為 0 台鎖定手牌）。

## Capabilities

### New Capabilities
<!-- 本次均為既有能力的演進與對齊，無須新增獨立頂層能力 -->

### Modified Capabilities
- `rules/turn-cycle`: 擴展「立直與天聽（公平版）」以支援吃／碰後宣告聽牌（預先提示、不揭露他家暗手）與過水中禁止宣告聽牌
- `rules/claim-arbitration`: 調整「QKMJ 0.95m 嚴格過水規則」解除時機為下次摸／補進任一非花牌即解除（該張不提供自摸），已宣告聽牌者放棄胡牌維持永久相公
- `rules/scoring`: 釐清副露宣告聽牌不計立直 1 台，並規範 `ScoreResult.Fans` 順序將立直／天聽排於一般台型之後、`連Ｎ拉Ｎ` 之前
- `table/table-actor`: 新增已宣告聽牌玩家之系統自動摸打與 `WithAutoPlayDelay` 非阻塞節奏控制需求
- `tui/tile-rendering`: 於 `GlyphSet` 與 `Palette` 擴充四家立直棒字形（Narrow UTF-8／Wide CJK／Pure ASCII 三模式雙欄對齊）與紅黑／無色樣式
- `tui/table-canvas`: 將動作列左移一欄改為 6 項含「聽」三態顯示、實作四家立直棒座標繪製與宣告／相公訊息回饋
- `tui/shell-and-inputs`: 對齊 6 項動作列游標／按鍵與已宣告聽牌期間鎖定手動摸切之輸入狀態

## Impact

- **受影響套件**：`internal/rules`（`decompose.go`、`turn.go`、`scoring.go`）、`internal/table`（`actor.go`、`types.go`、`errors.go`、`projector.go`、`settlement.go`）、`internal/tui`（`glyphs.go`、`render_table.go`、`render_seats.go`、`model.go`、`input.go`）、`internal/bot`（`bot.go`、`state.go`、`heuristic.go`）。
- **外部介面與相容性**：
  - `table.WithAutoPlayDelay(time.Duration)` 為向後相容之新增選用 Functional Option。
  - `internal/rules` 不變量維持純函式、零 goroutine、零系統時鐘；`AGENTS.md` 不變量 #2（隱藏資訊隔離）完全維持。
  - 現有針對 5 項動作列座標（`col=60+3i`）、門清限定 `FindRiichiDiscardTiles` 與舊版過水解除行為之單元測試將同步更新以符合新規格。
