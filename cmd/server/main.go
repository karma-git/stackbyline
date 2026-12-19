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

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/karma-git/stackbyline/internal/app"
	"github.com/karma-git/stackbyline/internal/store"
)

func main() {
	backfill := flag.Bool("backfill-git-html", false, "restore missing published Git HTML from pinned commits and exit")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	cfg, err := app.ConfigFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if err = store.Migrate(ctx, pool); err != nil {
		log.Fatal(err)
	}
	if *backfill {
		if err = app.BackfillGitHTML(ctx, cfg, pool); err != nil {
			log.Fatal(err)
		}
		return
	}
	h, err := app.New(ctx, cfg, pool)
	if err != nil {
		log.Fatal(err)
	}
	if cfg.Process == "worker" {
		app.RunJobs(ctx, cfg, pool)
		return
	}
	if cfg.NATS != "" && cfg.Process != "web" {
		done := make(chan struct{})
		go func() { defer close(done); app.RunJobs(ctx, cfg, pool) }()
		defer func() { cancel(); <-done }()
	}
	srv := &http.Server{Addr: cfg.Addr, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan error, 1)
	go func() { log.Printf("serving on %s (demo=%t)", cfg.Addr, cfg.Demo); done <- srv.ListenAndServe() }()
	select {
	case <-ctx.Done():
		stop, release := context.WithTimeout(context.Background(), 10*time.Second)
		defer release()
		if err := srv.Shutdown(stop); err != nil {
			log.Print(err)
		}
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}
}
