CREATE TABLE source (
    id         INTEGER PRIMARY KEY,
    account    INTEGER REFERENCES account(id) ON DELETE CASCADE,
    key        TEXT    NOT NULL,
    name       TEXT    NOT NULL DEFAULT '',
    url        TEXT    NOT NULL,
    enabled    INTEGER NOT NULL DEFAULT 1,
    added_at   TEXT    NOT NULL,
    removed_at TEXT
);

CREATE UNIQUE INDEX source_account_key ON source(account, key);
CREATE INDEX source_key ON source(key);

ALTER TABLE vacancy ADD COLUMN own_sources_only INTEGER NOT NULL DEFAULT 0;

CREATE TRIGGER account_starter_sources AFTER INSERT ON account
BEGIN
    INSERT INTO source (account, key, name, url, enabled, added_at)
    SELECT NEW.id, key, name, url, 0, NEW.created_at FROM source WHERE account IS NULL;
END;
