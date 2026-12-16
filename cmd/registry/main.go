// Command registry serves the Oxunspace plugin catalog.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/oxuntech/registry/internal/catalog"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on")
	data := flag.String("data", "data/plugins.json", "catalog file")
	packages := flag.String("packages", "data/packages", "folder with plugin files: <name>/<version>/<file>")
	flag.Parse()

	c, err := catalog.Load(*data)
	if err != nil {
		log.Fatalf("load catalog: %v", err)
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           c.Handler(*packages),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()

	log.Printf("registry listening on http://%s (%d plugins)", *addr, len(c.Search("")))
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve: %v", err)
	}
}
