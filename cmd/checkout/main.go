// Command checkout runs a local reference HTTP service and outbox worker.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/franchb/lean-go-fsm/examples/checkout/service"
	"github.com/franchb/lean-go-fsm/workflow"
	_ "github.com/lib/pq"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	addr := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	file := flag.String("db", "checkout.db", "SQLite workflow file when CHECKOUT_POSTGRES_DSN is unset")
	ledger := flag.String("processor", "processor.db", "independent mock processor file")
	fail := flag.Bool("fail-shipping", false, "simulate definitive shipping failure")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	store, err := open(ctx, *file)
	if err != nil {
		return err
	}
	defer store.Close()
	processor, err := service.OpenLedger(*ledger, *fail)
	if err != nil {
		return err
	}
	defer processor.Close()
	worker := service.Worker{Store: store, Processor: processor, Lease: 15 * time.Second}
	server := http.Server{Addr: *addr, Handler: service.Handler(store), ReadHeaderTimeout: 5 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			stop, release := context.WithTimeout(context.Background(), 5*time.Second)
			defer release()
			return server.Shutdown(stop)
		case err := <-done:
			return err
		case <-ticker.C:
			if _, err := worker.Once(ctx); err != nil && !errors.Is(err, workflow.ErrBusy) {
				log.Println("worker", err)
			}
		}
	}
}
func open(ctx context.Context, file string) (workflow.Store, error) {
	dsn := os.Getenv("CHECKOUT_POSTGRES_DSN")
	if dsn == "" {
		return workflow.SQLite(ctx, file)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	s, err := workflow.Postgres(ctx, db)
	if err != nil {
		db.Close()
	}
	return s, err
}
