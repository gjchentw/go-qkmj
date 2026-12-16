## Context

`internal/bot/google.go` 透過純 Go 標準庫 `net/http` 呼叫 Google Decisions API（`POST /v1beta/decisions`，`x-goog-api-key` 認證），目前預設模型為 `DefaultDecisionModel = "gemini-decision-1"`。Google 於 2026-12-15 發布 `gemini-decision-2`，維持相同端點、相同 JSON 介面與相同定價（`$0.10 / 1M input tokens`，輸出免費），並將 Decision Index 提升至 79、延遲降至 120–170 ms、強化長上下文（256K）與中文細節理解。

檢視現有程式碼後發現：
1. `internal/bot/google.go:23` 僅需切換 `DefaultDecisionModel = "gemini-decision-2"`，既有 `WithDecisionModel`、`QKMJ_GEMINI_DECISION_MODEL`、`--gemini-decision-model` 均可直接運作。
2. `internal/bot/google.go:228` 預設 `minConfidence = 0.0`，並無針對 Decision 1 寫死的吃／碰或放槍機率門檻。
3. `internal/bot/heuristic.go:693-722`（`formatBoardContext`）最後一行 `任務：...` 沒有 `\n`，且 `decideRemote` 未防禦性補換行，與官方 Decisions API「相鄰文字區塊直連不自動補空白」之規範不符。
4. `formatBoardContext` 目前僅截最後 8 張捨牌、未包含 `view.PublicMelds`，限制了 Decision 2 綜合全場海底牌與他家副露進行攻守判斷的能力。

## Goals / Non-Goals

**Goals**
- 將預設決策模型升級為 `gemini-decision-2`，保留無痛覆寫／退回機制。
- 落實 Decisions API 官方文字區塊分隔規範（非空 `Input` 一律確保以 `\n` 結尾）。
- 在 `formatBoardContext` 補齊完整公開捨牌與他家公開副露（固定相對稱謂、暗槓嚴格遮蔽牌面），讓 Decision 2 發揮長上下文攻守能力，同時維持零隱藏資訊外洩與極低 Token 增量（每手約多 100–200 input tokens，成本約 `$0.00001–0.00002`）。

**Non-Goals**
- **不更動預設 `minConfidence`（維持 `0.0`）**：目前沒有寫死的 Decision 1 觸發門檻；若未來進行大規模 self-play 校準，再透過既有的 `WithMinConfidence` 調整。
- **不將單一 `choice` 問題拆成多題**：現有架構已在單次請求共享輸入中對所有合法候選（含本機精確計算之 `[向聽 / 有效進張 / 安全度]` 提示）做一次平行評分，維持最低延遲與單純決策流，避免不必要的規則耦合。
- **不變更 `DefaultDecisionTimeout`（`2s`）與 `DefaultChatModel`（`gemini-3.8-flash`）**。
- **不於單元測試呼叫真實外部 API**（全部使用 `httptest.Server` 離線驗證）。

## Decisions

1. **切換常數與註解（`internal/bot/google.go`）**：
   - `DefaultDecisionModel = "gemini-decision-2"`。
   - 更新 `DefaultDecisionModel` 與 `GoogleClient` 註解。
2. **防禦性 `Input` 換行分隔（`internal/bot/google.go` + `internal/bot/heuristic.go`）**：
   - 抽出純函式 `ensureTrailingNewline(s string) string`：若 `s != ""` 且 `!strings.HasSuffix(s, "\n")`，回傳 `s + "\n"`，否則原樣回傳。
   - `decideRemote` 設定 `Input: ensureTrailingNewline(req.PromptText)`；`formatBoardContext` 亦在 `任務：` 行尾寫入 `\n`。雙重保障確保即使外部測試或呼叫端傳入無換行 `PromptText` 仍符合官方規範。
3. **完整公開捨牌與他家副露格式化（`internal/bot/heuristic.go`）**：
   - 捨牌河：改以 `已捨牌：` 依序輸出 `view.River` 全數牌面（若為空則省略該行），不再截取最後 8 張。
   - 他家副露：依固定相對順序 `view.Seat.Next()`（下家）、`view.Seat.Opposite()`（對家）、`view.Seat.Prev()`（上家）掃描 `view.PublicMelds`，抽出小型純函式 `formatPublicMeldForDecision(m rules.PublicMeld) string`：
     - `rules.MeldConcealedKong` → 一律輸出 `"暗槓"`（**絕對不讀取 `m.Tiles`**，防止任何潛在牌面外洩）。
     - `rules.MeldChow` / `rules.MeldPong` / `rules.MeldExposedKong` / `rules.MeldAddedKong` → 輸出中文種類前綴（`吃`/`碰`/`明槓`/`加槓`）加牌面（如 `碰一萬一萬一萬`）。
     - 若任一他家有副露，輸出一行 `他家副露：下家(...)；對家(...)；上家(...)`；皆無副露則省略該行以省 Token。
   - 嚴格保留 `警告：有他家已宣告立直\n`，確保既有的 `TestDecisionInstructions_LiteralContract` 字面契約不破。
4. **測試鎖定（`internal/bot/google_test.go`、`internal/bot/heuristic_test.go`、`cmd/qkmj/main_test.go`）**：
   - `cmd/qkmj/main_test.go`：將環境變數覆寫測試對齊 `bot.DefaultDecisionModel` 並新增「未設環境變數時預設為 `gemini-decision-2`，設為 `gemini-decision-1` 時可退回」驗證。
   - `internal/bot/google_test.go`：斷言 `DefaultDecisionModel == "gemini-decision-2"`、預設請求 `model == "gemini-decision-2"`、以及送出之 `input`（即使原 `PromptText` 無 `\n`）必以 `\n` 結尾。
   - `internal/bot/heuristic_test.go`：新增測試驗證 12 張捨牌全數保留、他家公開副露以相對稱謂呈現、暗槓牌面完全遮蔽、且尾端具 `\n`。

## Risks / Trade-offs

- [模型輸出機率分布與 Decision 1 略有差異] → 現有程式無寫死信心門檻，且對局期遇無效鍵、逾時或錯誤仍無縫退回本機 16 張啟發式策略；運維亦可透過 `QKMJ_GEMINI_DECISION_MODEL=gemini-decision-1` 即時回滾，零停機風險。
- [捨牌河全量送出略增單次輸入 Token] → 一局最多約 70 張捨牌（約 150 tokens），在 `$0.10 / 1M` 定價下成本幾乎可忽略，遠小於避免放槍帶來的棋力收益。
- [暗槓牌面誤洩風險] → 透過 `formatPublicMeldForDecision` 對 `MeldConcealedKong` 硬性短路回傳 `"暗槓"`，並以單元測試刻意塞入暗槓牌面驗證輸出中絕不包含該牌面字串。
