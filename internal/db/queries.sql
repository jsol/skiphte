-- name: AddDate :exec
INSERT INTO dates (date) VALUES (?) ON CONFLICT DO NOTHING;

-- name: DeleteDate :execrows
DELETE FROM dates WHERE date = ?;

-- name: DatesFrom :many
SELECT date FROM dates WHERE date >= ? ORDER BY date;

-- name: AttendanceFrom :many
SELECT date, pedell, status FROM attendance WHERE date >= ? ORDER BY date, pedell;

-- name: SetAttendance :exec
INSERT INTO attendance (date, pedell, status) VALUES (?, ?, ?)
ON CONFLICT (date, pedell) DO UPDATE SET status = excluded.status;
