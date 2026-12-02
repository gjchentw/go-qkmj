# Spec Delta

## ADDED Requirements

### Requirement: 伺服器金鑰原子持久化（SQLite 與 rqlite 多節點共享）
`internal/store` SHALL 透過版本化內嵌 Migration（`002_server_keys.sql`）建立 `server_keys` 資料表，並提供語意化原子方法 `GetOrCreateServerKey(ctx, keyName, generateFn)`。當指定 `keyName` 尚不存在時，呼叫 `generateFn` 產生金鑰並以 `INSERT OR IGNORE` 搭配同交易查詢回傳權威金鑰；若已存在或遭遇多節點併發寫入競爭，MUST 回傳資料庫中既有金鑰且不覆寫，確保單節點重啟與 `rqlite` 多節點叢集維持完全一致的金鑰與 SSH fingerprint。

#### Scenario: 多節點併發首次啟動取得同一份 SSH 主機金鑰
- **WHEN** 兩個 `Store` 實例同時對同一資料庫呼叫 `GetOrCreateServerKey(ctx, "ssh_host_ed25519", genFn)`
- **THEN** 兩者皆回傳完全相同的金鑰位元組且後續重啟仍讀回同一份金鑰，不發生覆寫或重複鍵錯誤

#### Scenario: 空白金鑰名稱或空產生器於邊界被拒絕
- **WHEN** 呼叫端傳入空 `keyName` 或 `nil` `generateFn`（或 `generateFn` 回傳空切片）呼叫 `GetOrCreateServerKey`
- **THEN** 方法立即回傳匹配 `ErrInvalidInput` 之錯誤且不寫入資料庫
