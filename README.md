# skiphte

Pedellskiphte: one page showing which pedells can come on which of the
planned dates.

- The table lists every pedell and every date from today on, with their
  answer (ja, nej, kanske or -) and, per date, the number of "ja": most in
  green, fewest in red.
- "Redigera" picks a pedell; their answers for the upcoming dates are then
  set with radio buttons and "spara".
- Pedells are added under "Ny pedell" with an id (pedell N is shown as
  "N.0"; the next free number is suggested) and a name of at most 50
  characters: Swedish letters a–ö, spaces and hyphens.
- Dates are added ("Nytt datum", YYYY-MM-DD) and removed ("Radera datum");
  only dates in the current year. Removing a date removes its answers.

There is no login: anyone who can reach the page can change it.

## Running

```sh
SKIPHTE_DB=./skiphte.db SKIPHTE_PATH=/skiphte LISTEN_PORT=8080 go run ./cmd/skiphte
# → http://localhost:8080/skiphte/
```

`SKIPHTE_PATH` is the URL path the app is served under (default `/`, the
whole site). Everything outside it answers 404, `/skiphte` redirects to
`/skiphte/`, and all links, forms and redirects carry the prefix. A reverse
proxy in front must pass the path through unchanged (not strip it).

Under systemd it runs socket activated (`packaging/skiphte.socket`,
`/run/skiphte.sock`) with the database in `/var/lib/skiphte/skiphte.db`.
"Today" and "this year" follow the service's time zone (`TZ` in the unit).

## Development

- Schema: `internal/db/migrations/` (embedded, applied in order, version in
  `PRAGMA user_version`); queries: `internal/db/queries.sql`, then
  `sqlc generate`.
- `go vet ./... && go test -race ./...`
