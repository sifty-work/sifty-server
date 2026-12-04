UPDATE application_field
SET answer='[]', source='', note='', asks='[]', sources='[]', revision=revision+1
WHERE lower(label) GLOB '*gender*'
   OR lower(label) GLOB '*race*'
   OR lower(label) GLOB '*ethnic*'
   OR lower(label) GLOB '*hispanic*'
   OR lower(label) GLOB '*latino*'
   OR lower(label) GLOB '*disabilit*'
   OR lower(label) GLOB '*veteran*'
   OR lower(label) GLOB '*criminal*'
   OR lower(label) GLOB '*conviction*';

DELETE FROM answer_version
WHERE (form, key) IN (
    SELECT form, key FROM application_field
    WHERE lower(label) GLOB '*gender*'
       OR lower(label) GLOB '*race*'
       OR lower(label) GLOB '*ethnic*'
       OR lower(label) GLOB '*hispanic*'
       OR lower(label) GLOB '*latino*'
       OR lower(label) GLOB '*disabilit*'
       OR lower(label) GLOB '*veteran*'
       OR lower(label) GLOB '*criminal*'
       OR lower(label) GLOB '*conviction*'
);

DELETE FROM qa
WHERE lower(question) GLOB '*gender*'
   OR lower(question) GLOB '*race*'
   OR lower(question) GLOB '*ethnic*'
   OR lower(question) GLOB '*hispanic*'
   OR lower(question) GLOB '*latino*'
   OR lower(question) GLOB '*disabilit*'
   OR lower(question) GLOB '*veteran*'
   OR lower(question) GLOB '*criminal*'
   OR lower(question) GLOB '*conviction*';
