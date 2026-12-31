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
	"github.com/karma-git/appkit-go/appkit/httpserver"
	"github.com/karma-git/stackbyline/internal/app"
	"github.com/karma-git/stackbyline/internal/store"
)

func main() {
	opt, err := app.ParseStartup(os.Args[1:], os.LookupEnv, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	db, err := pgxpool.ParseConfig(opt.DatabaseURL)
	if err != nil {
		log.Fatal("invalid DATABASE_URL")
	}
	if opt.CheckConfig {
		log.Print("configuration valid")
		return
	}
	cfg := opt.Config
	ctx, cancel := shutdownContext()
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, db)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if err = store.Migrate(ctx, pool); err != nil {
		log.Fatal(err)
	}
	if opt.BackfillGitHTML {
		if err = app.BackfillGitHTML(ctx, cfg, pool); err != nil {
			log.Fatal(err)
		}
		return
	}
	h, err := app.New(ctx, cfg, pool)
	if err != nil {
		log.Fatal(err)
	}
	if err := serve(ctx, cfg, h, func(ctx context.Context) { app.RunJobs(ctx, cfg, pool) }); err != nil {
		log.Fatal(err)
	}
}

func shutdownContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func serve(ctx context.Context, cfg app.Config, h http.Handler, runJobs func(context.Context)) error {
	if cfg.Process == "worker" {
		runJobs(ctx)
		return nil
	}
	srv, err := httpserver.NewServer(httpserver.ServerConfig{
		Addr: cfg.Addr, Handler: h,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
	})
	if err != nil {
		return err
	}
	if err := srv.Start(ctx); err != nil {
		return err
	}
	log.Printf("serving on %s (demo=%t)", srv.Addr(), cfg.Demo)
	if cfg.JobsEnabled() && cfg.Process != "web" {
		jobs, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); runJobs(jobs) }()
		defer func() { cancel(); <-done }()
	}
	select {
	case <-ctx.Done():
		stop, release := context.WithTimeout(context.Background(), 10*time.Second)
		defer release()
		if err := srv.Stop(stop); err != nil {
			log.Print(err)
		}
		return nil
	case <-srv.Done():
		return srv.Err()
	}
}
