UPDATE decision SET reason = 'closed' WHERE lower(reason) IN ('vacancy is closed', 'vacancy is stale');
UPDATE decision SET reason = 'not_suitable' WHERE lower(reason) = 'not suitable';
