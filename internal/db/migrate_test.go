package db

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenMigratesAndReopens(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "skiphte.db")
	conn, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	q := New(conn)
	if err := q.AddDate(ctx, "2026-04-05"); err != nil {
		t.Fatal(err)
	}
	conn.Close()

	// Reopening does not re-run the schema and keeps the data.
	conn, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	q = New(conn)
	if got, err := q.DatesFrom(ctx, ""); err != nil || len(got) != 1 {
		t.Fatalf("after reopen: %v, %v", got, err)
	}
	// The constraints hold.
	for _, a := range []SetAttendanceParams{
		{Date: "2026-04-06", Pedell: 1, Status: "ja"},       // no such date
		{Date: "2026-04-05", Pedell: 0, Status: "ja"},       // no pedell 0.0
		{Date: "2026-04-05", Pedell: 1, Status: "kanhända"}, // unknown status
	} {
		if err := q.SetAttendance(ctx, a); err == nil {
			t.Errorf("%+v was accepted", a)
		}
	}
	if err := q.AddDate(ctx, "5 april"); err == nil {
		t.Error("a date not as YYYY-MM-DD was accepted")
	}
}
