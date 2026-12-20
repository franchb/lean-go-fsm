// Package opaque_test checks replies from a scanner whose public document
// name can be reused. The handler owns its SQL and never calls fsmtest.
package opaque_test

import (
	"cmp"
	"database/sql"
	"net/url"
	"path/filepath"
	"sync"
	"testing"

	"github.com/franchb/lean-go-fsm/fsmtest"
	_ "github.com/mattn/go-sqlite3"
)

type reply struct {
	name, instance string
	version        *int
	verdict        string
}

type scanner struct {
	db  *sql.DB
	bug string
}

func (s scanner) report(r reply) (bool, error) {
	if s.bug == "default to zero" && r.version == nil {
		r.version = new(0)
	}
	result, err := s.db.Exec(`UPDATE scans SET verdict=?
		WHERE name=? AND verdict='pending'
		  AND (instance=? OR ?) AND (version=? OR ?)`,
		r.verdict, r.name, r.instance, s.bug == "skip instance", r.version, s.bug == "skip version")
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

type scan struct {
	instance string
	version  int
	verdict  string
}

func (s scanner) read(t *testing.T, name string) scan {
	t.Helper()
	var row scan
	if err := s.db.QueryRow("SELECT instance,version,verdict FROM scans WHERE name=?", name).
		Scan(&row.instance, &row.version, &row.verdict); err != nil {
		t.Fatal(err)
	}
	return row
}

// Versions belong to a single instance. Check identity before ordering them.
func checkRejected(t *testing.T, s scanner, r reply, want fsmtest.Relation) fsmtest.Relation {
	t.Helper()
	before := s.read(t, r.name)
	got := fsmtest.CompareID(&r.instance, &before.instance)
	if got == fsmtest.SameID {
		got = fsmtest.CompareVersion(r.version, &before.version, cmp.Compare[int])
	}
	if got != want || before.verdict != "pending" {
		t.Fatalf("setup: got %s reply, verdict %s, want %s reply while pending", got, before.verdict, want)
	}
	accepted, err := s.report(r)
	if err != nil {
		t.Fatal(err)
	}
	if accepted || s.read(t, r.name) != before {
		return got
	}
	return ""
}

// Return the first class of invalid reply that the handler accepted
// or used to change the stored scan.
func checkScanner(t *testing.T, bug string) fsmtest.Relation {
	t.Helper()
	file := url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(t.TempDir(), "scans.db")), RawQuery: "_busy_timeout=5000"}
	open := func() *sql.DB {
		db, err := sql.Open("sqlite3", file.String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	s := scanner{db: open(), bug: bug}
	exec := func(query string) {
		t.Helper()
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE scans(name TEXT PRIMARY KEY, instance TEXT DEFAULT(hex(randomblob(16))),
		version INTEGER DEFAULT 0, verdict TEXT DEFAULT 'pending')`)
	exec("INSERT INTO scans(name) VALUES('invoice')")
	first := s.read(t, "invoice")
	late := reply{"invoice", first.instance, &first.version, "failed"}

	exec("UPDATE scans SET version=version+1 WHERE name='invoice'")
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s.db = open()
	if failed := checkRejected(t, s, late, fsmtest.Older); failed != "" {
		return failed
	}

	// Same public name and version as the first scan, fresh instance.
	exec("INSERT OR REPLACE INTO scans(name) VALUES('invoice')")
	current := s.read(t, "invoice")
	if current.version != first.version {
		t.Fatal("expected replacement to reuse initial version")
	}
	if failed := checkRejected(t, s, late, fsmtest.DifferentID); failed != "" {
		return failed
	}
	missing := reply{"invoice", current.instance, nil, "failed"}
	if failed := checkRejected(t, s, missing, fsmtest.LeftAbsent); failed != "" {
		return failed
	}

	raceReports(t, s, late, current)
	return ""
}

// A real zero version must still win against the old worker.
func raceReports(t *testing.T, s scanner, late reply, current scan) {
	t.Helper()
	valid := reply{late.name, current.instance, &current.version, "passed"}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for want, r := range map[bool]reply{false: late, true: valid} {
		wg.Go(func() {
			<-start
			accepted, err := s.report(r)
			if err != nil || accepted != want {
				t.Errorf("report %s: accepted=%v, error=%v", r.verdict, accepted, err)
			}
		})
	}
	close(start)
	wg.Wait()
	current.verdict = valid.verdict
	if got := s.read(t, valid.name); got != current {
		t.Fatalf("after race: got %+v, want %+v", got, current)
	}
}

func TestScannerReplies(t *testing.T) {
	if got := checkScanner(t, ""); got != "" {
		t.Fatalf("mishandled %s reply", got)
	}
	for bug, want := range map[string]fsmtest.Relation{
		"skip version":    fsmtest.Older,
		"skip instance":   fsmtest.DifferentID,
		"default to zero": fsmtest.LeftAbsent,
	} {
		t.Run(bug, func(t *testing.T) {
			if got := checkScanner(t, bug); got != want {
				t.Fatalf("mishandled reply class: got %q, want %q", got, want)
			}
		})
	}
}
