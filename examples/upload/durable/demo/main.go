// Command demo prepares one completed upload and drains its pending actions to a
// separate SQLite database. Run the two operations in separate processes.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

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
	if len(args) != 2 || (args[0] != "prepare" && args[0] != "drain") {
		return errors.New("usage: demo (prepare|drain) <directory>")
	}
	if err := os.MkdirAll(args[1], 0755); err != nil {
		return err
	}
	s, err := durable.Open(filepath.Join(args[1], "upload.db"))
	if err != nil {
		return err
	}
	defer s.Close()
	ctx := context.Background()
	if args[0] == "prepare" {
		return prepare(ctx, s)
	}
	dest, err := receiver.Open(filepath.Join(args[1], "receiver.db"))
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

func prepare(ctx context.Context, s *durable.Store) error {
	snap, err := s.Load(ctx, "demo")
	if errors.Is(err, sql.ErrNoRows) {
		err = s.Create(ctx, "demo")
	}
	if err != nil {
		return err
	}
	inputs := []machine.Input{machine.InputBegin(42), machine.InputSent(11), machine.InputAck(42, 11)}
	for i, input := range inputs {
		if int64(i) >= snap.Version {
			if err := s.Apply(ctx, "demo", int64(i), input); err != nil {
				return err
			}
		}
	}
	return nil
}
