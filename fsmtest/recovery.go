package fsmtest

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// RecoveryPoint identifies the boundary at which the adapter must stop.
type RecoveryPoint string

const (
	BeforeCommit  RecoveryPoint = "before-commit"  // Writes staged in the transaction.
	AfterCommit   RecoveryPoint = "after-commit"   // Durable, before delivery.
	AfterDelivery RecoveryPoint = "after-delivery" // Provider called, before acknowledgement.
)

const namedPrefix = "named/"

// NamedPoint identifies an application boundary between durable writes.
// Give the point a nonblank name. Report the checkpoint actually reached.
// Leave Interruption.Point empty if the command returned without pausing.
func NamedPoint(name string) RecoveryPoint {
	return RecoveryPoint(namedPrefix + name)
}

func (p RecoveryPoint) valid() bool {
	switch p {
	case BeforeCommit, AfterCommit, AfterDelivery:
		return true
	}
	name, named := strings.CutPrefix(string(p), namedPrefix)
	return named && strings.TrimSpace(name) != ""
}

// ClientOutcome records exactly one business reply or transport failure.
// Use a distinct failure such as "no reply" when the caller lost the reply.
type ClientOutcome struct {
	Reply, Failure string
}

func (c ClientOutcome) valid() bool { return (c.Reply == "") != (c.Failure == "") }

// RecoveryObservation separates the committed state and cumulative local
// action log from external delivery attempts, including repeated attempts.
// Details can expose other durable values such as the revision or pending flag.
type RecoveryObservation struct {
	Observation
	Attempts []string
	Details  map[string]string
}

// Interruption reports the actual command and boundary reached by the
// handler, together with the outcome observed by the client.
type Interruption struct {
	ID     string
	Point  RecoveryPoint
	Client ClientOutcome
}

// RecoveryCase describes one interruption and retry on a fresh instance.
// Reopened is observed before any recovery work runs.
type RecoveryCase struct {
	ID, Event   string
	Point       RecoveryPoint
	Initial     RecoveryObservation
	Interrupted ClientOutcome
	Reopened    RecoveryObservation
	Retried     ClientOutcome
	Final       RecoveryObservation
}

// RecoveryAdapter controls the handler, interruption and storage. Interrupt
// must wait for evidence of the point and stop the handler before returning.
// Restart reopens the same store without automatic recovery. Retry submits
// the original ID and event. Return Go errors for unexpected adapter failures.
type RecoveryAdapter struct {
	Observe   func() (RecoveryObservation, error)
	Interrupt func(id, event string, point RecoveryPoint) (Interruption, error)
	Restart   func() error
	Retry     func(id, event string) (ClientOutcome, error)
}

// CheckRecovery compares the client outcomes, local commits and delivery
// attempts independently. Run a fresh instance for every boundary.
func CheckRecovery(c RecoveryCase, a RecoveryAdapter) error {
	if a.Observe == nil || a.Interrupt == nil || a.Restart == nil || a.Retry == nil {
		return fmt.Errorf("fsmtest: missing recovery callback")
	}
	if c.ID == "" || c.Event == "" || !c.Interrupted.valid() || !c.Retried.valid() ||
		c.Initial.State == "" || c.Reopened.State == "" || c.Final.State == "" {
		return fmt.Errorf("fsmtest: expected a command, three states and one reply or failure per call")
	}
	if !c.Point.valid() {
		return fmt.Errorf("fsmtest: invalid recovery point %q", c.Point)
	}
	if err := c.checkRecovery(a); err != nil {
		return fmt.Errorf("fsmtest: command %q at %q: %w", c.ID, c.Point, err)
	}
	return nil
}

func (c RecoveryCase) checkRecovery(a RecoveryAdapter) error {
	if err := a.compare("initial", c.Initial); err != nil {
		return err
	}
	stop, err := a.Interrupt(c.ID, c.Event, c.Point)
	if err != nil {
		return fmt.Errorf("interrupt: %w", err)
	}
	if stop.ID != c.ID || stop.Point != c.Point {
		return fmt.Errorf("requested boundary was not reached: observed command %q at %q", stop.ID, stop.Point)
	}
	if stop.Client != c.Interrupted {
		return fmt.Errorf("interrupted client: got %+v, want %+v", stop.Client, c.Interrupted)
	}
	if err := a.Restart(); err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	if err := a.compare("after restart", c.Reopened); err != nil {
		return err
	}
	reply, err := a.Retry(c.ID, c.Event)
	if err != nil {
		return fmt.Errorf("retry: %w", err)
	}
	if reply != c.Retried {
		return fmt.Errorf("retry client: got %+v, want %+v", reply, c.Retried)
	}
	return a.compare("after retry", c.Final)
}

func (a RecoveryAdapter) compare(stage string, want RecoveryObservation) error {
	got, err := a.Observe()
	if err != nil {
		return fmt.Errorf("%s: %w", stage, err)
	}
	switch {
	case got.State != want.State:
		return fmt.Errorf("%s: state %q, want %q", stage, got.State, want.State)
	case !maps.Equal(got.Details, want.Details):
		return fmt.Errorf("%s: details %q, want %q", stage, got.Details, want.Details)
	case !slices.Equal(got.Actions, want.Actions):
		return fmt.Errorf("%s: local actions %q, want %q", stage, got.Actions, want.Actions)
	case !slices.Equal(got.Attempts, want.Attempts):
		return fmt.Errorf("%s: delivery attempts %q, want %q", stage, got.Attempts, want.Attempts)
	}
	return nil
}
