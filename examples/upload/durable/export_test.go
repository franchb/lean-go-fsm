package durable

import (
	"testing"

	"github.com/mattn/go-sqlite3"
)

// InstallBeforeCommitBarrier pauses the real Apply transaction after its last
// outbox insert. The SQLite function and trigger live only on the test connection.
func (s *Store) InstallBeforeCommitBarrier(t *testing.T, pause func() int) {
	t.Helper()
	s.db.SetMaxOpenConns(1)
	conn, err := s.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Raw(func(driver any) error {
		return driver.(*sqlite3.SQLiteConn).RegisterFunc("pause_worker", pause, false)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(t.Context(), `CREATE TEMP TRIGGER crash_at_commit AFTER INSERT ON outbox
		WHEN NEW.kind = 'Commit' BEGIN SELECT pause_worker(); END`); err != nil {
		t.Fatal(err)
	}
}
