UPDATE vacancy
SET location = 'Remote' || substr(location, 12)
WHERE substr(location, 1, 11) = 'TELECOMMUTE';
