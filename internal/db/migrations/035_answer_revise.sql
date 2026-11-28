WITH RECURSIVE peel(form, position, rest) AS (
    SELECT form, position, ltrim(text, (' ' || char(9, 10, 11, 12, 13))) FROM answer_chat
    WHERE role = 'user' AND (substr(ltrim(text, (' ' || char(9, 10, 11, 12, 13))), 1, 4) = '> Q:' OR substr(ltrim(text, (' ' || char(9, 10, 11, 12, 13))), 1, 2) = 'Q:')
    UNION ALL
    SELECT form, position, CASE WHEN instr(rest, char(10)) = 0 THEN '' ELSE substr(rest, instr(rest, char(10)) + 1) END
    FROM peel
    WHERE substr(ltrim(rest, ' ' || char(9)), 1, 1) = '>' OR substr(ltrim(rest, ' ' || char(9)), 1, 2) IN ('Q:', 'A:')
),
stripped(form, position, text) AS (
    SELECT form, position, trim(rest, (' ' || char(9, 10, 11, 12, 13))) FROM (SELECT form, position, rest, MIN(length(rest)) FROM peel GROUP BY form, position)
    UNION ALL
    SELECT form, position, trim(text, (' ' || char(9, 10, 11, 12, 13))) FROM answer_chat
    WHERE role = 'user' AND NOT (substr(ltrim(text, (' ' || char(9, 10, 11, 12, 13))), 1, 4) = '> Q:' OR substr(ltrim(text, (' ' || char(9, 10, 11, 12, 13))), 1, 2) = 'Q:')
)
INSERT INTO said (text, company, created_at)
SELECT text, company, created_at FROM (
    SELECT st.text AS text, v.company AS company, MIN(c.created_at) AS created_at
    FROM stripped st
    JOIN answer_chat c ON c.form = st.form AND c.position = st.position
    JOIN vacancy v ON v.id = st.form
    WHERE st.text <> '' AND NOT EXISTS (SELECT 1 FROM said s WHERE s.text = st.text)
    GROUP BY st.text
) ORDER BY created_at, text;

DROP TABLE answer_chat;

CREATE TABLE answer_version (
    form       INTEGER NOT NULL REFERENCES application_form(vacancy) ON DELETE CASCADE,
    key        TEXT    NOT NULL,
    position   INTEGER NOT NULL,
    answer     TEXT    NOT NULL,
    source     TEXT    NOT NULL,
    created_at TEXT    NOT NULL,
    PRIMARY KEY (form, key, position)
) WITHOUT ROWID;

INSERT INTO answer_version (form, key, position, answer, source, created_at)
SELECT form, key, 1, answer, source, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
FROM application_field WHERE answer <> '[]' AND source <> '';
