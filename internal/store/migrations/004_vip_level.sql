ALTER TABLE accounts ADD COLUMN vip_level INTEGER NOT NULL DEFAULT 0;

UPDATE accounts
SET vip_level = CASE
    WHEN exp >= 100000 AND balance >= 500000 THEN 5
    WHEN exp >= 50000  AND balance >= 250000 THEN 4
    WHEN exp >= 20000  AND balance >= 100000 THEN 3
    WHEN exp >= 10000  AND balance >= 50000  THEN 2
    WHEN exp >= 5000   AND balance >= 30000  THEN 1
    ELSE 0
END;
