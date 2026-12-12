package consumer_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/franchb/lean-go-fsm/saga"
)

func TestSagaRollback(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "saga.db")
	s := openOrderFile(t, path)
	reserve := saga.Undo{Run: "checkout", Key: "reserve", Kind: "release", Payload: []byte("item-2")}
	pay := saga.Undo{Run: "checkout", Key: "pay", Kind: "refund", Payload: []byte("125")}
	write := func(f func(*sql.Tx) error) {
		t.Helper()
		if err := s.Outbox.Transaction(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	write(func(tx *sql.Tx) error {
		if err := saga.Install(ctx, tx); err != nil {
			return err
		}
		if err := saga.Start(ctx, tx, pay.Run); err != nil {
			return err
		}
		for _, u := range []saga.Undo{reserve, pay, pay} {
			if err := saga.Confirm(ctx, tx, u); err != nil {
				return err
			}
		}
		return nil
	})
	check := func(want *saga.Undo) {
		t.Helper()
		write(func(tx *sql.Tx) error {
			got, ok, err := saga.Next(ctx, tx, pay.Run)
			if err != nil {
				return err
			}
			if ok != (want != nil) || ok && !reflect.DeepEqual(got, *want) {
				t.Fatal(got, ok, want)
			}
			return nil
		})
	}
	check(nil)
	write(func(tx *sql.Tx) error {
		wrong := pay
		wrong.Payload = []byte("999")
		if err := saga.Confirm(ctx, tx, wrong); !errors.Is(err, saga.ErrReuse) {
			t.Fatal(err)
		}
		return saga.Finish(ctx, tx, pay.Run, false)
	})
	check(&pay)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openOrderFile(t, path)
	check(&pay)
	ack := func(key string, want bool) func(*sql.Tx) error {
		return func(tx *sql.Tx) error {
			got, err := saga.Ack(ctx, tx, pay.Run, key)
			if got != want {
				t.Fatal(key, got, err)
			}
			return err
		}
	}
	write(ack(reserve.Key, false))
	lost := errors.New("abort save")
	if err := s.Outbox.Transaction(ctx, func(tx *sql.Tx) error {
		if err := ack(pay.Key, true)(tx); err != nil {
			return err
		}
		return lost
	}); !errors.Is(err, lost) {
		t.Fatal(err)
	}
	check(&pay)
	write(ack(pay.Key, true))
	write(ack(pay.Key, false))
	check(&reserve)
	write(ack(reserve.Key, true))
	check(nil)
	write(func(tx *sql.Tx) error {
		if err := saga.Finish(ctx, tx, pay.Run, true); !errors.Is(err, saga.ErrClosed) {
			t.Fatal(err)
		}
		if err := saga.Start(ctx, tx, "success"); err != nil {
			return err
		}
		u := pay
		u.Run = "success"
		if err := saga.Confirm(ctx, tx, u); err != nil {
			return err
		}
		if err := saga.Finish(ctx, tx, u.Run, true); err != nil {
			return err
		}
		if _, ok, err := saga.Next(ctx, tx, u.Run); ok || err != nil {
			t.Fatal(ok, err)
		}
		return nil
	})
}
