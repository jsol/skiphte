package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jsol/skiphte/internal/db"
)

type env struct {
	t   *testing.T
	srv *Server
	ts  *httptest.Server
	c   *http.Client
	now time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvAt(t, "")
}

func newEnvAt(t *testing.T, base string) *env {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	srv, err := New(conn, base)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, srv: srv, now: time.Date(2026, time.March, 10, 12, 0, 0, 0, time.Local)}
	srv.Now = func() time.Time { return e.now }
	e.ts = httptest.NewServer(srv.Handler())
	t.Cleanup(e.ts.Close)
	e.c = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return e
}

func (e *env) get(path string) (*http.Response, string) {
	e.t.Helper()
	resp, err := e.c.Get(e.ts.URL + path)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func (e *env) post(path string, form url.Values) *http.Response {
	e.t.Helper()
	req, _ := http.NewRequest("POST", e.ts.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", e.ts.URL)
	resp, err := e.c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func expectRedirect(t *testing.T, what string, resp *http.Response, to string) {
	t.Helper()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != to {
		t.Fatalf("%s: %d → %q, want 303 → %q", what, resp.StatusCode, resp.Header.Get("Location"), to)
	}
}

func contains(t *testing.T, what, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Fatalf("%s: missing %q in\n%s", what, w, body)
		}
	}
}

func lacks(t *testing.T, what, body string, unwanted ...string) {
	t.Helper()
	for _, w := range unwanted {
		if strings.Contains(body, w) {
			t.Fatalf("%s: unexpected %q in\n%s", what, w, body)
		}
	}
}

func TestValidName(t *testing.T) {
	for _, n := range []string{"Anna", "Åsa Öberg", "Per-Erik Ärlig", "x", strings.Repeat("ö", 50)} {
		if !validName(n) {
			t.Errorf("validName(%q) = false", n)
		}
	}
	for _, n := range []string{"", " ", "-", "André", "Anna2", "Anna!", "<b>", "Anna\tB", strings.Repeat("ö", 51)} {
		if validName(n) {
			t.Errorf("validName(%q) = true", n)
		}
	}
}

func TestPedells(t *testing.T) {
	e := newEnv(t)

	_, body := e.get("/")
	contains(t, "no pedells", body, "Inga pedeller än", `name="id" id="newid" required min="1" step="1" value="1"`)
	lacks(t, "no pedells", body, `<select name="pedell"`)

	expectRedirect(t, "add", e.post("/pedells", url.Values{"id": {"33"}, "name": {"  Åsa   Öberg-Ärlig "}}), "/?pedell=33")
	expectRedirect(t, "add lower id", e.post("/pedells", url.Values{"id": {"4"}, "name": {"Per"}}), "/?pedell=4")
	expectRedirect(t, "taken id", e.post("/pedells", url.Values{"id": {"33"}, "name": {"Någon"}}), "/?error=taken")
	for _, id := range []string{"0", "-1", "x", "", "1.5", "99999999999999999999"} {
		expectRedirect(t, "bad id "+id, e.post("/pedells", url.Values{"id": {id}, "name": {"Anna"}}), "/?error=id")
	}
	for _, name := range []string{"", "   ", "André", "Anna<script>", strings.Repeat("a", 51)} {
		expectRedirect(t, "bad name "+name, e.post("/pedells", url.Values{"id": {"40"}, "name": {name}}), "/?error=name")
	}
	expectRedirect(t, "50 characters", e.post("/pedells", url.Values{"id": {"34"}, "name": {strings.Repeat("ä", 50)}}), "/?pedell=34")

	_, body = e.get("/?pedell=33")
	contains(t, "listed in id order", body,
		"<th>4.0 Per</th>", "<th>33.0 Åsa Öberg-Ärlig</th>", "<th>34.0 "+strings.Repeat("ä", 50)+"</th>",
		`<option value="33" selected>33.0 Åsa Öberg-Ärlig</option>`,
		"Pedell 33.0 Åsa Öberg-Ärlig kan följande datum:",
		`value="35"`) // next suggested id
	if strings.Index(body, "<th>4.0 Per</th>") > strings.Index(body, "<th>33.0") {
		t.Fatal("pedells not in id order")
	}
	lacks(t, "refused", body, "Någon", "40.0")
	_, body = e.get("/?error=taken")
	contains(t, "taken message", body, "Det finns redan en pedell med det id:t.")
}

func TestFlow(t *testing.T) {
	e := newEnv(t)

	for _, p := range []struct{ id, name string }{{"1", "Ett"}, {"3", "Tre"}, {"7", "Sju"}} {
		e.post("/pedells", url.Values{"id": {p.id}, "name": {p.name}})
	}
	var body string

	expectRedirect(t, "add", e.post("/dates", url.Values{"date": {"2026-04-05"}}), "/")
	expectRedirect(t, "add, no leading zeros", e.post("/dates", url.Values{"date": {"2026-5-3"}}), "/")
	expectRedirect(t, "add twice", e.post("/dates", url.Values{"date": {"2026-04-05"}}), "/")
	expectRedirect(t, "add past date this year", e.post("/dates", url.Values{"date": {"2026-01-02"}}), "/")
	expectRedirect(t, "add other year", e.post("/dates", url.Values{"date": {"2027-01-02"}}), "/?error=year")
	expectRedirect(t, "add nonsense", e.post("/dates", url.Values{"date": {"igår"}}), "/?error=date")

	_, body = e.get("/")
	contains(t, "dates", body, "<th title=\"2026-04-05 (söndag)\">5/4</th>", ">3/5</th>")
	lacks(t, "past date", body, "2026-01-02")
	if strings.Count(body, "<option>2026-04-05</option>") != 1 {
		t.Fatalf("date listed once for deletion:\n%s", body)
	}
	_, body = e.get("/?error=year")
	contains(t, "error", body, "Datumet måste vara i år.")
	contains(t, "date input", body, `type="date" name="date" id="adddate"`)
	_, body = e.get("/?error=<script>")
	lacks(t, "unknown error", body, "<script>", `class="error"`)

	// Pedell 3 edits: no radios checked yet.
	_, body = e.get("/?pedell=3")
	contains(t, "edit form", body, "Pedell 3.0 Tre kan följande datum:", `<option value="3" selected>3.0 Tre</option>`,
		`name="2026-04-05" value="kanske">`)
	lacks(t, "nothing checked", body, "checked")

	expectRedirect(t, "attendance", e.post("/attendance", url.Values{
		"pedell": {"3"}, "2026-04-05": {"ja"}, "2026-05-03": {"nej"},
		"2026-01-02": {"ja"}, // past: ignored
		"2026-06-01": {"ja"}, // not a date: ignored
	}), "/?pedell=3")
	expectRedirect(t, "attendance", e.post("/attendance", url.Values{
		"pedell": {"7"}, "2026-04-05": {"kanske"}, "2026-05-03": {"maybe"},
	}), "/?pedell=7")

	_, body = e.get("/?pedell=3")
	contains(t, "saved", body,
		`name="2026-04-05" value="ja" checked>`, `name="2026-05-03" value="nej" checked>`,
		"<tr><th>3.0 Tre</th><td class=\"ja\">ja</td><td class=\"nej\">nej</td></tr>",
		"<tr><th>7.0 Sju</th><td class=\"kanske\">kanske</td><td class=\"none\">-</td></tr>",
		"<tr><th>1.0 Ett</th><td class=\"none\">-</td><td class=\"none\">-</td></tr>",
		// One "ja" on 5/4 is the most, none on 3/5 the fewest.
		"<tr><th>Totalt:</th><td class=\"ja\">1</td><td class=\"nej\">0</td></tr>")

	// Changing an answer updates it.
	e.post("/attendance", url.Values{"pedell": {"3"}, "2026-04-05": {"kanske"}})
	_, body = e.get("/")
	contains(t, "changed", body, "<tr><th>3.0 Tre</th><td class=\"kanske\">kanske</td><td class=\"nej\">nej</td></tr>")

	// Unknown pedells are refused.
	for _, p := range []string{"0", "2", "34", "x", ""} {
		if resp := e.post("/attendance", url.Values{"pedell": {p}, "2026-04-05": {"ja"}}); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("pedell %q: %d", p, resp.StatusCode)
		}
	}

	// Deleting a date removes its answers too; adding it again starts empty.
	expectRedirect(t, "delete nothing", e.post("/dates/delete", url.Values{"date": {""}}), "/")
	expectRedirect(t, "delete", e.post("/dates/delete", url.Values{"date": {"2026-04-05"}}), "/")
	_, body = e.get("/")
	lacks(t, "deleted", body, "2026-04-05")
	e.post("/dates", url.Values{"date": {"2026-04-05"}})
	_, body = e.get("/")
	contains(t, "re-added", body, "<tr><th>3.0 Tre</th><td class=\"none\">-</td><td class=\"nej\">nej</td></tr>")
}

func TestTotalsColours(t *testing.T) {
	cols := []column{{Date: "a"}, {Date: "b"}, {Date: "c"}, {Date: "d"}}
	got := totals(cols, map[string]int{"a": 3, "b": 1, "c": 2})
	want := []cell{{"ja", "3"}, {"nej", "1"}, {"kanske", "2"}, {"nej", "0"}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("totals = %v, want %v", got, want)
		}
	}
	// Nobody has answered: every date is the most.
	got = totals(cols[:2], map[string]int{})
	if got[0].Class != "ja" || got[1].Class != "ja" {
		t.Fatalf("empty totals = %v", got)
	}
}

func TestCrossOriginRefused(t *testing.T) {
	e := newEnv(t)
	req, _ := http.NewRequest("POST", e.ts.URL+"/dates", strings.NewReader("date=2026-04-05"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example")
	resp, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin POST: %d", resp.StatusCode)
	}
	_, body := e.get("/")
	lacks(t, "nothing added", body, "2026-04-05")
}

func TestHeadersAndStatic(t *testing.T) {
	e := newEnv(t)
	resp, body := e.get("/")
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "style-src 'self'") {
		t.Fatalf("CSP: %q", csp)
	}
	contains(t, "asset link", body, `href="/static/style.css?v=`+staticVersion+`"`)
	resp, body = e.get("/static/style.css")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, ".kanske") {
		t.Fatalf("style.css: %d", resp.StatusCode)
	}
	if resp, _ := e.get("/nope"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("/nope: %d", resp.StatusCode)
	}
}

func TestCleanBasePath(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "/": "", "/skiphte": "/skiphte", "/skiphte/": "/skiphte", "/a/b-c_d.e~f/": "/a/b-c_d.e~f",
	} {
		if got, err := CleanBasePath(in); err != nil || got != want {
			t.Errorf("CleanBasePath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"skiphte", "/a//b", "/a/../b", "/./a", "/a/.", "//", "/a b", "/{x}", "/a?b", "/a#b", "/å"} {
		if got, err := CleanBasePath(in); err == nil {
			t.Errorf("CleanBasePath(%q) = %q, want an error", in, got)
		}
	}
}

func TestBasePath(t *testing.T) {
	e := newEnvAt(t, "/pedell/skiphte/")

	// Nothing outside the base path is served.
	for _, p := range []string{"/", "/dates", "/static/style.css", "/pedell", "/pedell/skiphtex"} {
		if resp, _ := e.get(p); resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s: %d, want 404", p, resp.StatusCode)
		}
	}
	if resp := e.post("/dates", url.Values{"date": {"2026-04-05"}}); resp.StatusCode != http.StatusNotFound {
		t.Errorf("POST /dates: %d, want 404", resp.StatusCode)
	}

	resp, _ := e.get("/pedell/skiphte")
	if resp.StatusCode != http.StatusMovedPermanently || resp.Header.Get("Location") != "/pedell/skiphte/" {
		t.Fatalf("base without slash: %d → %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	expectRedirect(t, "add pedell", e.post("/pedell/skiphte/pedells", url.Values{"id": {"3"}, "name": {"Tre"}}), "/pedell/skiphte/?pedell=3")
	resp, body := e.get("/pedell/skiphte/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("base: %d", resp.StatusCode)
	}
	contains(t, "links under the base", body,
		`href="/pedell/skiphte/static/style.css?v=`+staticVersion+`"`,
		`action="/pedell/skiphte/"`, `action="/pedell/skiphte/pedells"`, `action="/pedell/skiphte/dates"`, `action="/pedell/skiphte/dates/delete"`)
	if resp, _ := e.get("/pedell/skiphte/static/style.css"); resp.StatusCode != http.StatusOK {
		t.Fatalf("style.css: %d", resp.StatusCode)
	}

	expectRedirect(t, "add", e.post("/pedell/skiphte/dates", url.Values{"date": {"2026-04-05"}}), "/pedell/skiphte/")
	expectRedirect(t, "bad date", e.post("/pedell/skiphte/dates", url.Values{"date": {"x"}}), "/pedell/skiphte/?error=date")
	expectRedirect(t, "attendance", e.post("/pedell/skiphte/attendance",
		url.Values{"pedell": {"3"}, "2026-04-05": {"ja"}}), "/pedell/skiphte/?pedell=3")
	_, body = e.get("/pedell/skiphte/?pedell=3")
	contains(t, "saved", body, `action="/pedell/skiphte/attendance"`, `name="2026-04-05" value="ja" checked>`)
	expectRedirect(t, "delete", e.post("/pedell/skiphte/dates/delete", url.Values{"date": {"2026-04-05"}}), "/pedell/skiphte/")
}
