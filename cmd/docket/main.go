// Command docket serves the Docket task manager.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/khushmeeet/docket/internal/server"
	"github.com/khushmeeet/docket/internal/store"
)

func main() {
	addr := flag.String("addr", envOr("DOCKET_ADDR", "127.0.0.1:8080"), "address to listen on")
	db := flag.String("db", envOr("DATABASE_URL", "postgres://localhost/docket"), "PostgreSQL connection URL")
	hosts := flag.String("hosts", os.Getenv("DOCKET_HOSTS"), "more host names that the browser may use, comma-separated, such as the Tailscale name")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(*addr, *db, allowedHosts(*addr, *hosts), log); err != nil {
		log.Error("docket stopped", "error", err)
		os.Exit(1)
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// allowedHosts gives the host names from -hosts, and the host of -addr when it is a
// single address, so -addr 100.x.y.z:8080 works without -hosts.
func allowedHosts(addr, list string) []string {
	var hosts []string
	for _, h := range strings.Split(list, ",") {
		if h = strings.TrimSpace(h); h != "" {
			hosts = append(hosts, h)
		}
	}
	if h, _, err := net.SplitHostPort(addr); err == nil && h != "" {
		if ip := net.ParseIP(h); ip == nil || !ip.IsUnspecified() {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

func run(addr, dbURL string, hosts []string, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, dbURL)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return err
	}
	srv, err := server.New(st, log)
	if err != nil {
		return err
	}
	srv.AllowHosts(hosts...)

	hs := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		// Long enough to send images over a slow connection. The write time counts from
		// the start of the request, so it has the time to read the request in it.
		ReadTimeout:  2 * time.Minute,
		WriteTimeout: 2*time.Minute + 30*time.Second,
		IdleTimeout:  2 * time.Minute,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("docket is listening", "addr", addr)
		errc <- hs.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return hs.Shutdown(shutdown)
}
