CREATE TABLE account (
    id         INTEGER PRIMARY KEY,
    login      TEXT NOT NULL UNIQUE,
    password   TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE session (
    token_hash   BLOB NOT NULL PRIMARY KEY,
    account_id   INTEGER NOT NULL REFERENCES account(id) ON DELETE CASCADE,
    created_at   TEXT NOT NULL,
    last_used_at TEXT NOT NULL
) WITHOUT ROWID;

CREATE INDEX session_account ON session(account_id);
CREATE INDEX session_last_used ON session(last_used_at);

CREATE TRIGGER account_password_ends_sessions AFTER UPDATE OF password ON account
BEGIN
    DELETE FROM session WHERE account_id = NEW.id;
END;
