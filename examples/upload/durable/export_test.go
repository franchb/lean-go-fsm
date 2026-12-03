package durable

import (
	"testing"

	"github.com/mattn/go-sqlite3"
)

// InstallOutboxBarrier pauses a real transition after the specified
// outbox insert. The SQLite function and trigger live only on the test connection.
func (s *Store) InstallOutboxBarrier(t *testing.T, kind string, pause func() int) {
	t.Helper()
	s.db.SetMaxOpenConns(1)
	conn, err := s.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Raw(func(driver any) error {
		return driver.(*sqlite3.SQLiteConn).RegisterFunc("pause_worker", func(action string) int {
			if action == kind {
				return pause()
			}
			return 0
		}, false)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(t.Context(), `CREATE TEMP TRIGGER crash_at_commit AFTER INSERT ON outbox
		BEGIN SELECT pause_worker(NEW.kind); END`); err != nil {
		t.Fatal(err)
	}
}
