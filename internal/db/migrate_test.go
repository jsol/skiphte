package db

import (
	"context"
	"path/filepath"
	"strings"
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
	// Pedells: ids are unique and positive, names 1–50 characters (not bytes).
	if n, err := q.AddPedell(ctx, AddPedellParams{ID: 1, Name: strings.Repeat("ö", 50)}); err != nil || n != 1 {
		t.Fatalf("add pedell: %d, %v", n, err)
	}
	if n, err := q.AddPedell(ctx, AddPedellParams{ID: 1, Name: "Igen"}); err != nil || n != 0 {
		t.Errorf("same id again: %d, %v", n, err)
	}
	for _, p := range []AddPedellParams{{ID: 0, Name: "Noll"}, {ID: 2, Name: ""}, {ID: 2, Name: strings.Repeat("a", 51)}} {
		if _, err := q.AddPedell(ctx, p); err == nil {
			t.Errorf("pedell %+v was accepted", p)
		}
	}
	if err := q.SetAttendance(ctx, SetAttendanceParams{Date: "2026-04-05", Pedell: 1, Status: "ja"}); err != nil {
		t.Errorf("answer for pedell 1: %v", err)
	}
	if err := q.SetAttendance(ctx, SetAttendanceParams{Date: "2026-04-05", Pedell: 2, Status: "ja"}); err == nil {
		t.Error("answer for a pedell that does not exist was accepted")
	}
	if err := q.AddDate(ctx, "5 april"); err == nil {
		t.Error("a date not as YYYY-MM-DD was accepted")
	}
}
