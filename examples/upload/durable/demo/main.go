// Command demo prepares an upload, runs its timer worker, or drains pending actions.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
	"github.com/franchb/lean-go-fsm/examples/upload/durable/internal/receiver"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	const usage = "usage: demo (prepare|drain|timers) <directory> or demo wait <directory> [ack-timeout]"
	if len(args) < 2 || len(args) > 3 || (len(args) == 3 && args[0] != "wait") {
		return errors.New(usage)
	}
	switch args[0] {
	case "prepare", "drain", "wait", "timers":
	default:
		return errors.New(usage)
	}
	var opts durable.Options
	if len(args) == 3 {
		delay, err := time.ParseDuration(args[2])
		if err != nil || delay <= 0 {
			return errors.New("ack-timeout must be a positive duration")
		}
		opts.AckTimeout = delay
	}
	if err := os.MkdirAll(args[1], 0755); err != nil {
		return err
	}
	s, err := durable.OpenWithOptions(filepath.Join(args[1], "upload.db"), opts)
	if err != nil {
		return err
	}
	defer s.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch args[0] {
	case "prepare", "wait":
		return prepare(ctx, s, args[0] == "prepare")
	case "timers":
		err := s.RunTimers(ctx, 250*time.Millisecond)
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	default:
		return drain(ctx, s, args[1])
	}
}

func drain(ctx context.Context, s *durable.Store, dir string) error {
	dest, err := receiver.Open(filepath.Join(dir, "receiver.db"))
	if err != nil {
		return err
	}
	defer dest.Close()
	for {
		ok, err := s.DeliverNext(ctx, "demo", func(ctx context.Context, d durable.Delivery) error {
			if err := receiver.Accept(ctx, dest, d); err != nil {
				return err
			}
			fmt.Printf("%s/%d/%d %s\n", d.ID.UploadID, d.ID.Version, d.ID.Index, d.Kind)
			return nil
		})
		if err != nil || !ok {
			return err
		}
	}
}

func prepare(ctx context.Context, s *durable.Store, acknowledge bool) error {
	snap, err := s.Load(ctx, "demo")
	if errors.Is(err, sql.ErrNoRows) {
		err = s.Create(ctx, "demo")
	}
	if err != nil {
		return err
	}
	inputs := []machine.Input{machine.InputBegin(42), machine.InputSent(11)}
	if acknowledge {
		inputs = append(inputs, machine.InputAck(42, 11))
	}
	for i, input := range inputs {
		if int64(i) >= snap.Version {
			if err := s.Apply(ctx, "demo", int64(i), input); err != nil {
				return err
			}
		}
	}
	return nil
}
