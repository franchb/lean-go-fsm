package durable_test

import (
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func TestApplyOnceSurvivesLostReply(t *testing.T) {
	ctx := t.Context()
	if os.Getenv("FSM_UPLOAD_TEST_MODE") == "lose-reply" {
		worker := workerStore(t, os.Getenv("FSM_UPLOAD_TEST_DIR"))
		if v, err := worker.ApplyOnce(ctx, "upload", "resume-8", 3, m.InputResume(8)); err != nil || v != 4 {
			t.Fatalf("first submission = %d, %v", v, err)
		}
		fmt.Print(barrier)
		select {}
	}
	dir := t.TempDir()
	s := workerStore(t, dir)
	if err := s.Create(ctx, "upload"); err != nil {
		t.Fatal(err)
	}
	applyInput(t, s, 0, m.InputBegin(42))
	applyInput(t, s, 1, m.InputSent(7))
	applyInput(t, s, 2, m.InputPause())
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	killAt(t, command(t, "TestApplyOnceSurvivesLostReply", dir, "lose-reply"))

	s = workerStore(t, dir)
	applyInput(t, s, 4, m.InputAck(42, 8))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = workerStore(t, dir)
	if v, err := s.ApplyOnce(ctx, "upload", "resume-8", 3, m.InputResume(8)); err != nil || v != 4 {
		t.Fatalf("stale retry = %d, %v; want original receipt 4", v, err)
	}
	if _, err := s.ApplyOnce(ctx, "upload", "resume-8", 5, m.InputResume(9)); !errors.Is(err, durable.ErrCommandReuse) {
		t.Fatalf("changed argument = %v", err)
	}
	assertRecovery(t, s, 5, m.NodeDone(), "SendPart/0", "ArmTimer/7", "CancelTimer/7", "ArmTimer/8", "CancelTimer/8", "Commit/8")
}

func TestApplyOnceConcurrentDuplicates(t *testing.T) {
	dir := t.TempDir()
	first, second := workerStore(t, dir), workerStore(t, dir)
	if err := first.Create(t.Context(), "upload"); err != nil {
		t.Fatal(err)
	}
	type result struct {
		version int64
		err     error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for _, s := range []*durable.Store{first, second} {
		go func() {
			<-start
			v, err := s.ApplyOnce(t.Context(), "upload", "begin-42", 0, m.InputBegin(42))
			results <- result{v, err}
		}()
	}
	close(start)
	for range 2 {
		r := <-results
		if r.version != 1 || r.err != nil {
			t.Errorf("concurrent submission = %d, %v", r.version, r.err)
		}
	}
	assertRecovery(t, first, 1, m.NodeSending(), "SendPart/0")
}
