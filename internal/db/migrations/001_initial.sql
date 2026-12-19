-- Pedells: id N is shown as "N.0". Names are checked by the app (Swedish
-- letters, space and hyphen); the database only bounds them.
CREATE TABLE pedells (
    id   INTEGER NOT NULL PRIMARY KEY CHECK (id > 0),
    name TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 50)
) STRICT;

-- Dates when the pedells may meet, as YYYY-MM-DD.
CREATE TABLE dates (
    date TEXT NOT NULL PRIMARY KEY CHECK (date IS strftime('%Y-%m-%d', date))
) STRICT;

-- Whether a pedell can come on a date. Deleting a date deletes its answers.
CREATE TABLE attendance (
    date   TEXT    NOT NULL REFERENCES dates(date) ON DELETE CASCADE,
    pedell INTEGER NOT NULL REFERENCES pedells(id) ON DELETE CASCADE,
    status TEXT    NOT NULL CHECK (status IN ('ja', 'nej', 'kanske')),
    PRIMARY KEY (date, pedell)
) STRICT;
