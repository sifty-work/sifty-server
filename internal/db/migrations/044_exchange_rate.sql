CREATE TABLE exchange_rate (
    currency TEXT NOT NULL PRIMARY KEY,
    rate     REAL NOT NULL,
    date     TEXT NOT NULL
) WITHOUT ROWID;
