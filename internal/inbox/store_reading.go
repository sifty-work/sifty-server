package inbox

const DecidedAsV = `EXISTS (SELECT 1 FROM decision d2 WHERE d2.vacancy=v.id)`

const UndecidedAsV = `NOT EXISTS (SELECT 1 FROM decision dr WHERE dr.vacancy=v.id)`
