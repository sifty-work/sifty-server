CREATE TABLE feature_flag (
    name    TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL
);

CREATE TABLE account_feature_flag (
    account INTEGER NOT NULL REFERENCES account(id) ON DELETE CASCADE,
    flag    TEXT NOT NULL,
    enabled INTEGER NOT NULL,
    PRIMARY KEY (account, flag)
);
