ALTER TABLE model_call ADD COLUMN account INTEGER REFERENCES account(id);
ALTER TABLE account DROP COLUMN models;
