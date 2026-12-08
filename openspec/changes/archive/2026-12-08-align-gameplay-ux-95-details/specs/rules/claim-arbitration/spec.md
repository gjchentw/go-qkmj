# rules/claim-arbitration Spec Delta

## ADDED Requirements

### Requirement: 吃牌副露吃進牌置中排列
當吃牌（`ClaimChow`）仲裁成立建立 `MeldChow` 時，系統 SHALL 將三張牌依 `[較小自家手牌, 吃進之牌, 較大自家手牌]` 順序存入 `Meld.Tiles`（吃最小張為 `[X+1, X, X+2]`、吃中間張為 `[X-1, X, X+1]`、吃最大張為 `[X-2, X, X-1]`），並原樣呈現於 `MeldDeclaredEvent` 與 `HandSnapshot`；`Meld.BaseTile()`、`Meld.Validate()` 與拆牌計台 MUST 維持不變。

#### Scenario: 吃最小張、中間張與最大張皆將吃進之牌置於索引 1
- **WHEN** 玩家分別以（A）五索、六索吃上家四索，（B）四索、六索吃上家五索，（C）四索、五索吃上家六索
- **THEN** 成立之 `MeldChow.Tiles` 依序為（A）`[五索, 四索, 六索]`、（B）`[四索, 五索, 六索]`、（C）`[四索, 六索, 五索]`，三者之 `BaseTile()` 皆為四索且皆通過 `Validate()`
