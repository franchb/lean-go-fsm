package sqliteoutbox_test

import (
	"path/filepath"
	"testing"

	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

func TestDatabaseRemembersItsInstanceTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "work.db")
	raw := func(_ string, payload []byte) ([]byte, error) { return payload, nil }
	q, err := sqliteoutbox.Open(path, "orders", raw, sqliteoutbox.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Close(); err != nil {
		t.Fatal(err)
	}
	if other, err := sqliteoutbox.Open(path, "uploads", raw, sqliteoutbox.Options{}); err == nil {
		other.Close()
		t.Fatal("opened order outbox as upload")
	}
	q, err = sqliteoutbox.Open(path, "orders", raw, sqliteoutbox.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Close(); err != nil {
		t.Fatal(err)
	}
}
