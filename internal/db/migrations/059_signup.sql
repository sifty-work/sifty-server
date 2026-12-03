CREATE TABLE signup (
    id         INTEGER PRIMARY KEY,
    email      TEXT NOT NULL COLLATE NOCASE,
    token_hash BLOB NOT NULL,
    created_at TEXT NOT NULL,
    address    TEXT NOT NULL,
    network    TEXT NOT NULL
);
