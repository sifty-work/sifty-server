UPDATE said SET topic = '' WHERE statement = '' AND topic != '' AND text = original;

UPDATE me
SET data = json_set(
    data,
    '$.confirmedFacts',
    (
        SELECT json_group_array(
            CASE
                WHEN coalesce(json_extract(value, '$.statement'), '') = ''
                 AND coalesce(json_extract(value, '$.wording'), '') = ''
                 AND coalesce(json_extract(value, '$.topic'), '') != ''
                THEN json(json_set(value, '$.topic', ''))
                ELSE json(value)
            END
            ORDER BY key
        )
        FROM json_each(data, '$.confirmedFacts')
    )
)
WHERE json_array_length(data, '$.confirmedFacts') > 0
  AND EXISTS (
        SELECT 1 FROM json_each(data, '$.confirmedFacts')
        WHERE coalesce(json_extract(value, '$.statement'), '') = ''
          AND coalesce(json_extract(value, '$.wording'), '') = ''
          AND coalesce(json_extract(value, '$.topic'), '') != ''
  );
