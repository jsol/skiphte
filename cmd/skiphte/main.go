// Command skiphte serves the pedell attendance page.
//
// Configuration (environment):
//
//	SKIPHTE_DB     SQLite database (default $STATE_DIRECTORY/skiphte.db)
//	SKIPHTE_PATH   URL path the app is served under, e.g. /skiphte
//	               (default /: the whole site); other paths answer 404
//
// It listens on the socket systemd passes in, or on LISTEN_PORT.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	sdsocket "github.com/jsol/sd_socket"

	"github.com/jsol/skiphte/internal/db"
	"github.com/jsol/skiphte/internal/web"
)

func main() {
	log.SetFlags(0) // journald adds timestamps
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	dbPath := os.Getenv("SKIPHTE_DB")
	if dbPath == "" {
		dbPath = filepath.Join(os.Getenv("STATE_DIRECTORY"), "skiphte.db")
	}
	base, err := web.CleanBasePath(os.Getenv("SKIPHTE_PATH"))
	if err != nil {
		return fmt.Errorf("SKIPHTE_PATH: %w", err)
	}
	conn, err := db.Open(context.Background(), dbPath)
	if err != nil {
		return err
	}
	defer conn.Close()

	srv, err := web.New(conn, base)
	if err != nil {
		return err
	}
	l, err := sdsocket.Listener()
	if err != nil {
		return err
	}
	log.Printf("serving %s/; database %s", base, dbPath)
	err = sdsocket.Serve(&http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}, l, 10*time.Second)
	if err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, sdsocket.ErrForcedShutdown) {
		return err
	}
	return nil
}
