-- Dates when the pedells may meet, as YYYY-MM-DD.
CREATE TABLE dates (
    date TEXT NOT NULL PRIMARY KEY CHECK (date IS strftime('%Y-%m-%d', date))
) STRICT;

-- Whether pedell N.0 can come on a date. Deleting a date deletes its answers.
CREATE TABLE attendance (
    date   TEXT    NOT NULL REFERENCES dates(date) ON DELETE CASCADE,
    pedell INTEGER NOT NULL CHECK (pedell > 0),
    status TEXT    NOT NULL CHECK (status IN ('ja', 'nej', 'kanske')),
    PRIMARY KEY (date, pedell)
) STRICT;
