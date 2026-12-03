UPDATE account SET state = 'active', models = 0 WHERE state = 'pending';

CREATE TABLE signup (
    id         INTEGER PRIMARY KEY,
    email      TEXT NOT NULL COLLATE NOCASE,
    token_hash BLOB NOT NULL,
    created_at TEXT NOT NULL,
    address    TEXT NOT NULL,
    network    TEXT NOT NULL
);

DROP INDEX IF EXISTS account_request_address;
DROP INDEX IF EXISTS account_request_network;
