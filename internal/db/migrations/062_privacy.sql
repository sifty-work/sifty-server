UPDATE application_field
SET answer='[]', source='', note='', asks='[]', sources='[]', revision=revision+1
WHERE (form, key) IN (
    SELECT form, key FROM (
        SELECT form, key,
               ' '||lower(replace(replace(replace(replace(replace(replace(replace(replace(replace(replace(label,
               '?',' '),',',' '),'.',' '),':',' '),'(',' '),')',' '),'/',' '),'-',' '),char(39),' '),'"',' '))||' ' AS n,
               ' '||lower(replace(key, '_', ' '))||' ' AS k
        FROM application_field
    )
    WHERE n LIKE '% gender %'
       OR n LIKE '% race %'
       OR n LIKE '% racial %'
       OR n LIKE '% ethnicity %'
       OR n LIKE '% hispanic %'
       OR n LIKE '% latino %'
       OR n LIKE '% veteran %'
       OR n LIKE '% disability %'
       OR n LIKE '% disabled %'
       OR n LIKE '% disabilities %'
       OR n LIKE '% criminal %'
       OR n LIKE '% convicted %'
       OR n LIKE '% conviction %'
       OR n LIKE '% felony %'
       OR n LIKE '% transgender %'
       OR n LIKE '% sexual orientation %'
       OR n LIKE '% sexual identity %'
       OR k LIKE '% gender %'
       OR k LIKE '% race %'
       OR k LIKE '% ethnicity %'
       OR k LIKE '% veteran %'
       OR k LIKE '% disability %'
       OR k LIKE '% disabled %'
       OR k LIKE '% criminal %'
       OR k LIKE '% transgender %'
       OR k LIKE '% sexual %'
);

DELETE FROM answer_version
WHERE (form, key) IN (
    SELECT form, key FROM (
        SELECT form, key,
               ' '||lower(replace(replace(replace(replace(replace(replace(replace(replace(replace(replace(label,
               '?',' '),',',' '),'.',' '),':',' '),'(',' '),')',' '),'/',' '),'-',' '),char(39),' '),'"',' '))||' ' AS n,
               ' '||lower(replace(key, '_', ' '))||' ' AS k
        FROM application_field
    )
    WHERE n LIKE '% gender %'
       OR n LIKE '% race %'
       OR n LIKE '% racial %'
       OR n LIKE '% ethnicity %'
       OR n LIKE '% hispanic %'
       OR n LIKE '% latino %'
       OR n LIKE '% veteran %'
       OR n LIKE '% disability %'
       OR n LIKE '% disabled %'
       OR n LIKE '% disabilities %'
       OR n LIKE '% criminal %'
       OR n LIKE '% convicted %'
       OR n LIKE '% conviction %'
       OR n LIKE '% felony %'
       OR n LIKE '% transgender %'
       OR n LIKE '% sexual orientation %'
       OR n LIKE '% sexual identity %'
       OR k LIKE '% gender %'
       OR k LIKE '% race %'
       OR k LIKE '% ethnicity %'
       OR k LIKE '% veteran %'
       OR k LIKE '% disability %'
       OR k LIKE '% disabled %'
       OR k LIKE '% criminal %'
       OR k LIKE '% transgender %'
       OR k LIKE '% sexual %'
);

DELETE FROM qa
WHERE id IN (
    SELECT id FROM (
        SELECT id,
               ' '||lower(replace(replace(replace(replace(replace(replace(replace(replace(replace(replace(question,
               '?',' '),',',' '),'.',' '),':',' '),'(',' '),')',' '),'/',' '),'-',' '),char(39),' '),'"',' '))||' ' AS n
        FROM qa
    )
    WHERE n LIKE '% gender %'
       OR n LIKE '% race %'
       OR n LIKE '% racial %'
       OR n LIKE '% ethnicity %'
       OR n LIKE '% hispanic %'
       OR n LIKE '% latino %'
       OR n LIKE '% veteran %'
       OR n LIKE '% disability %'
       OR n LIKE '% disabled %'
       OR n LIKE '% disabilities %'
       OR n LIKE '% criminal %'
       OR n LIKE '% convicted %'
       OR n LIKE '% conviction %'
       OR n LIKE '% felony %'
       OR n LIKE '% transgender %'
       OR n LIKE '% sexual orientation %'
       OR n LIKE '% sexual identity %'
);

UPDATE me SET data = json_remove(data, '$.demographics');
