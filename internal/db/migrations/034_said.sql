CREATE TABLE said (
    id         INTEGER PRIMARY KEY,
    text       TEXT NOT NULL,
    company    TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
