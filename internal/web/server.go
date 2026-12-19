// Package web serves the pedell attendance page: which pedells can come on
// which of the planned dates.
package web

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/jsol/skiphte/internal/db"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// Statuses a pedell can answer for a date, in the order they are offered.
var Statuses = []string{"ja", "nej", "kanske"}

const isoDate = "2006-01-02"

// weekdays are the Swedish day names, indexed by time.Weekday.
var weekdays = [...]string{"söndag", "måndag", "tisdag", "onsdag", "torsdag", "fredag", "lördag"}

// Server is the web app.
type Server struct {
	db   *sql.DB
	q    *db.Queries
	page *template.Template
	// base is the path the app is served under, without a trailing slash:
	// "" for the root, or e.g. "/skiphte".
	base string
	// Now is the clock; tests replace it.
	Now func() time.Time
}

// New creates the server on an open database, serving under basePath (see
// CleanBasePath).
func New(conn *sql.DB, basePath string) (*Server, error) {
	base, err := CleanBasePath(basePath)
	if err != nil {
		return nil, err
	}
	s := &Server{db: conn, q: db.New(conn), base: base, Now: time.Now}
	s.page, err = template.New("").Funcs(template.FuncMap{
		"asset": func(name string) string { return base + "/static/" + name + "?v=" + staticVersion },
		"path":  s.path,
	}).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return s, nil
}

// CleanBasePath checks the path the app is served under and returns it
// without a trailing slash: "", "/" → "" (the root); "/a/b/" → "/a/b".
// It must be absolute and plain: no "." or ".." segments, no empty segments,
// nothing that needs escaping in a URL.
func CleanBasePath(p string) (string, error) {
	if p == "" || p == "/" {
		return "", nil
	}
	trimmed := strings.TrimSuffix(p, "/")
	if !strings.HasPrefix(trimmed, "/") || path.Clean(trimmed) != trimmed {
		return "", fmt.Errorf("base path %q: must be an absolute path like /skiphte", p)
	}
	for _, seg := range strings.Split(trimmed[1:], "/") {
		if seg == "" || url.PathEscape(seg) != seg {
			return "", fmt.Errorf("base path %q: %q has characters that need escaping", p, seg)
		}
	}
	return trimmed, nil
}

// path makes an app path ("/", "/dates") into the URL path it is served at.
func (s *Server) path(p string) string { return s.base + p }

func (s *Server) redirect(w http.ResponseWriter, r *http.Request, p string) {
	http.Redirect(w, r, s.path(p), http.StatusSeeOther)
}

// Handler returns the app's routes behind its security middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /static/", cacheFor(365*24*time.Hour, http.StripPrefix("/static/", http.FileServerFS(static))))
	mux.HandleFunc("GET /{$}", s.index)
	mux.HandleFunc("POST /attendance", s.setAttendance)
	mux.HandleFunc("POST /dates", s.addDate)
	mux.HandleFunc("POST /dates/delete", s.deleteDate)
	mux.HandleFunc("POST /pedells", s.addPedell)
	if s.base == "" {
		return recoverer(securityHeaders(sameOrigin(mux)))
	}
	// Only the base path is served: "/skiphte" redirects to "/skiphte/",
	// everything outside it is 404.
	outer := http.NewServeMux()
	outer.Handle(s.base+"/", http.StripPrefix(s.base, mux))
	outer.Handle("GET "+s.base, http.RedirectHandler(s.base+"/", http.StatusMovedPermanently))
	return recoverer(securityHeaders(sameOrigin(outer)))
}

func (s *Server) today() string { return s.Now().Format(isoDate) }

type cell struct {
	Class string
	Text  string
}

type column struct {
	Date    string // YYYY-MM-DD
	Short   string // j/n
	Weekday string
}

type row struct {
	Pedell db.Pedell
	Cells  []cell
}

type choice struct {
	Status  string
	Checked bool
}

type editRow struct {
	column
	Choices []choice
}

type pageData struct {
	Columns    []column
	Rows       []row
	Totals     []cell
	Pedells    []db.Pedell
	Selected   *db.Pedell
	SelectedID int64 // Selected.ID, or 0
	Edit       []editRow
	NextID     int64 // suggested id for "Ny pedell"
	Error      string
}

// errorMessages are the only messages ?error= can show.
var errorMessages = map[string]string{
	"date":  "Ogiltigt datum, skriv det som ÅÅÅÅ-MM-DD.",
	"year":  "Datumet måste vara i år.",
	"id":    "Id måste vara ett heltal större än 0.",
	"taken": "Det finns redan en pedell med det id:t.",
	"name":  "Namnet måste vara 1–50 tecken: bokstäver a–ö, mellanslag och bindestreck.",
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	today := s.today()
	dates, err := s.q.DatesFrom(ctx, today)
	if err != nil {
		fail(w, r, err)
		return
	}
	answers, err := s.q.AttendanceFrom(ctx, today)
	if err != nil {
		fail(w, r, err)
		return
	}

	pedells, err := s.q.ListPedells(ctx)
	if err != nil {
		fail(w, r, err)
		return
	}

	status := map[int64]map[string]string{} // pedell → date → status
	visitors := map[string]int{}            // dates that have any answer → number of "ja"
	for _, a := range answers {
		p := a.Pedell
		if status[p] == nil {
			status[p] = map[string]string{}
		}
		status[p][a.Date] = a.Status
		n := visitors[a.Date]
		if a.Status == "ja" {
			n++
		}
		visitors[a.Date] = n
	}

	data := pageData{Pedells: pedells, NextID: 1, Error: errorMessages[r.URL.Query().Get("error")]}
	for _, d := range dates {
		t, err := time.ParseInLocation(isoDate, d, time.Local)
		if err != nil {
			fail(w, r, fmt.Errorf("stored date %q: %w", d, err))
			return
		}
		data.Columns = append(data.Columns, column{Date: d, Short: t.Format("2/1"), Weekday: weekdays[t.Weekday()]})
	}
	for _, p := range pedells {
		data.NextID = max(data.NextID, p.ID+1)
		rw := row{Pedell: p}
		for _, c := range data.Columns {
			v := status[p.ID][c.Date]
			if v == "" {
				v = "-"
			}
			rw.Cells = append(rw.Cells, cell{Class: classFor(v), Text: v})
		}
		data.Rows = append(data.Rows, rw)
	}
	data.Totals = totals(data.Columns, visitors)

	if id, err := strconv.ParseInt(r.URL.Query().Get("pedell"), 10, 64); err == nil {
		for i := range pedells {
			if pedells[i].ID == id {
				data.Selected, data.SelectedID = &pedells[i], id
			}
		}
	}
	if p := data.Selected; p != nil {
		for _, c := range data.Columns {
			e := editRow{column: c}
			for _, st := range Statuses {
				e.Choices = append(e.Choices, choice{Status: st, Checked: status[p.ID][c.Date] == st})
			}
			data.Edit = append(data.Edit, e)
		}
	}

	var buf strings.Builder
	if err := s.page.ExecuteTemplate(&buf, "page.html", data); err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, buf.String())
}

func classFor(status string) string {
	if status == "-" {
		return "none"
	}
	return status
}

// totals counts the "ja" answers per date and colours them: the most
// green, the fewest red, the rest yellow. The most and fewest are taken over
// the dates anyone has answered for; a date without answers counts 0.
func totals(cols []column, visitors map[string]int) []cell {
	first := true
	var lo, hi int
	for _, n := range visitors {
		if first || n < lo {
			lo = n
		}
		if first || n > hi {
			hi = n
		}
		first = false
	}
	out := make([]cell, 0, len(cols))
	for _, c := range cols {
		n := visitors[c.Date]
		class := "kanske"
		switch {
		case n == hi:
			class = "ja"
		case n <= lo:
			class = "nej"
		}
		out = append(out, cell{Class: class, Text: strconv.Itoa(n)})
	}
	return out
}

func (s *Server) setAttendance(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := strconv.ParseInt(r.PostFormValue("pedell"), 10, 64)
	if err == nil {
		_, err = s.q.GetPedell(ctx, p)
	}
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, strconv.ErrSyntax) || errors.Is(err, strconv.ErrRange) {
		http.Error(w, "Okänd pedell", http.StatusBadRequest)
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	err = s.inTx(ctx, func(q *db.Queries) error {
		dates, err := q.DatesFrom(ctx, s.today())
		if err != nil {
			return err
		}
		for _, d := range dates {
			st := r.PostFormValue(d)
			if !validStatus(st) {
				continue
			}
			if err := q.SetAttendance(ctx, db.SetAttendanceParams{Date: d, Pedell: p, Status: st}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	s.redirect(w, r, "/?pedell="+strconv.FormatInt(p, 10))
}

// maxNameLen is the longest pedell name, in characters.
const maxNameLen = 50

// validName reports whether a pedell name is 1–50 characters of Swedish
// letters (a–z, å, ä, ö in either case), spaces and hyphens, with at least
// one letter.
func validName(name string) bool {
	n, letters := 0, 0
	for _, c := range name {
		n++
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', strings.ContainsRune("åäöÅÄÖ", c):
			letters++
		case c == ' ' || c == '-':
		default:
			return false
		}
	}
	return letters > 0 && n <= maxNameLen
}

func (s *Server) addPedell(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(strings.TrimSpace(r.PostFormValue("id")), 10, 64)
	if err != nil || id < 1 {
		s.redirect(w, r, "/?error=id")
		return
	}
	name := strings.Join(strings.Fields(r.PostFormValue("name")), " ")
	if !validName(name) {
		s.redirect(w, r, "/?error=name")
		return
	}
	n, err := s.q.AddPedell(r.Context(), db.AddPedellParams{ID: id, Name: name})
	if err != nil {
		fail(w, r, err)
		return
	}
	if n == 0 {
		s.redirect(w, r, "/?error=taken")
		return
	}
	s.redirect(w, r, "/?pedell="+strconv.FormatInt(id, 10))
}

func validStatus(st string) bool {
	for _, v := range Statuses {
		if st == v {
			return true
		}
	}
	return false
}

// parseDate reads a date as YYYY-MM-DD (leading zeros optional).
func parseDate(v string) (time.Time, bool) {
	v = strings.TrimSpace(v)
	for _, layout := range []string{isoDate, "2006-1-2"} {
		if t, err := time.ParseInLocation(layout, v, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// thisYear parses a submitted date and checks that it is in the current
// year; only such dates can be added or removed.
func (s *Server) thisYear(w http.ResponseWriter, r *http.Request, v string) (string, bool) {
	t, ok := parseDate(v)
	if !ok {
		s.redirect(w, r, "/?error=date")
		return "", false
	}
	if t.Year() != s.Now().Year() {
		s.redirect(w, r, "/?error=year")
		return "", false
	}
	return t.Format(isoDate), true
}

func (s *Server) addDate(w http.ResponseWriter, r *http.Request) {
	d, ok := s.thisYear(w, r, r.PostFormValue("date"))
	if !ok {
		return
	}
	if err := s.q.AddDate(r.Context(), d); err != nil {
		fail(w, r, err)
		return
	}
	s.redirect(w, r, "/")
}

func (s *Server) deleteDate(w http.ResponseWriter, r *http.Request) {
	v := r.PostFormValue("date")
	if v == "" { // "Välj datum"
		s.redirect(w, r, "/")
		return
	}
	d, ok := s.thisYear(w, r, v)
	if !ok {
		return
	}
	if _, err := s.q.DeleteDate(r.Context(), d); err != nil {
		fail(w, r, err)
		return
	}
	s.redirect(w, r, "/")
}

func (s *Server) inTx(ctx context.Context, fn func(*db.Queries) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(s.q.WithTx(tx)); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// fail logs an error and answers 500 without revealing details.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("error: %s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'none'; style-src 'self'; "+
			"frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// sameOrigin refuses state-changing requests from other sites. Browsers send
// Origin on every POST; when it is missing (old clients, curl) Sec-Fetch-Site
// decides, and without either the request is allowed.
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); o != "" {
				u, err := url.Parse(o)
				if err != nil || u.Host != r.Host {
					http.Error(w, "Forbidden", http.StatusForbidden)
					return
				}
			} else if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func cacheFor(d time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d, immutable", int(d.Seconds())))
		next.ServeHTTP(w, r)
	})
}

// recoverer turns a panic into a 500 and a log line.
func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				log.Printf("error: %s %s: panic: %v", r.Method, r.URL.Path, rec)
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// staticVersion is a checksum of the static files, so a release with changed
// CSS gets new URLs instead of stale cached copies.
var staticVersion = func() string {
	h := sha256.New()
	fs.WalkDir(staticFS, "static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := staticFS.ReadFile(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s %d\n", path, len(data))
		h.Write(data)
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))[:16]
}()
