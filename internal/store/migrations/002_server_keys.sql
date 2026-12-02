CREATE TABLE IF NOT EXISTS server_keys (
    key_name TEXT PRIMARY KEY,
    key_pem TEXT NOT NULL,
    created_at TEXT NOT NULL
);
