CREATE TABLE waitlist (
    id        INTEGER PRIMARY KEY,
    email     TEXT NOT NULL UNIQUE COLLATE NOCASE,
    joined_at TEXT NOT NULL,
    address   TEXT NOT NULL,
    network   TEXT NOT NULL
);
