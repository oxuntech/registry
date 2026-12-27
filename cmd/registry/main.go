// Command registry serves the Oxunspace catalog: plugins, skills and MCP
// servers.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/oxuntech/registry/internal/catalog"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on")
	data := flag.String("data", "data/plugins.json", "catalog file; skills.json and servers.json are read beside it")
	packages := flag.String("packages", "data/packages", "folder with plugin files: <name>/<version>/<file>")
	export := flag.String("export", "", "write the catalog as plain files into this folder and exit")
	flag.Parse()

	c, err := catalog.Load(*data)
	if err != nil {
		log.Fatalf("load catalog: %v", err)
	}
	if err := c.LoadMore(filepath.Dir(*data)); err != nil {
		log.Fatalf("load catalog: %v", err)
	}
	if *export != "" {
		if err := c.Export(*packages, *export); err != nil {
			log.Fatalf("export: %v", err)
		}
		log.Printf("wrote %d plugins to %s", len(c.Search("")), *export)
		return
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           known(*addr, c.Handler(*packages)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	log.Printf("registry listening on http://%s (%d plugins)", ln.Addr(), len(c.Search("")))
	if err := run(ctx, srv, ln, 10*time.Second); err != nil {
		log.Fatalf("serve: %v", err)
	}
}

// known answers only requests that name this machine or the address it was
// told to listen on. A page in a browser can point a name of its own at
// 127.0.0.1, but the request then still carries that name.
func known(addr string, next http.Handler) http.Handler {
	own, _, _ := net.SplitHostPort(addr)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		if host != "localhost" && host != own && net.ParseIP(host) == nil {
			http.Error(w, "unknown host", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// run serves on ln until ctx is done, then shuts the server down and
// returns only when requests in flight have finished or grace has passed.
// Serve returns as soon as Shutdown starts, so it cannot be what run waits on.
func run(ctx context.Context, srv *http.Server, ln net.Listener, grace time.Duration) error {
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		_ = srv.Close()
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}
