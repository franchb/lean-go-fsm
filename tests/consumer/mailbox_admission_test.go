package consumer_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/order/durable"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

func TestAdmissionHTTPWorker(t *testing.T) {
	path := os.Getenv("FSM_ADMISSION_DB")
	if path == "" {
		t.Skip("subprocess")
	}
	store, err := durable.Open(path, sqliteoutbox.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	mux := http.NewServeMux()
	for name, event := range map[string]order.Event{"pay": order.EventPay(), "ship": order.EventShip()} {
		mux.HandleFunc("POST /"+name, func(w http.ResponseWriter, r *http.Request) {
			a, err := store.Admit(r.Context(), "order", name, event)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprint(w, a.Sequence)
		})
	}
	for i, route := range []string{"pay", "ship"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/"+route, nil))
		if w.Code != http.StatusAccepted || w.Body.String() != fmt.Sprint(i+1) {
			t.Fatalf("admission %s returned %d %s", route, w.Code, w.Body)
		}
	}
	fmt.Println("acknowledged 202 1 2")
	// No dispatch can start until the parent releases this pipe. The crash test
	// kills this process while it waits, after both HTTP acknowledgements.
	_, _ = bufio.NewReader(os.Stdin).ReadByte()
}

func TestDurableMailboxAdmission(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "orders.db")
	open := func() *durable.Store {
		s, err := durable.Open(path, sqliteoutbox.Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	provision := open()
	if err := provision.Create(ctx, "order", 1250); err != nil {
		t.Fatal(err)
	}
	if err := provision.Close(); err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAdmissionHTTPWorker$")
	child.Env = append(os.Environ(), "FSM_ADMISSION_DB="+path)
	child.Stderr = os.Stderr
	stdin, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if child.ProcessState == nil {
			child.Process.Kill()
			child.Wait()
		}
	}()
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || line != "acknowledged 202 1 2\n" {
		t.Fatalf("worker before crash: %q %v", line, err)
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err == nil {
		t.Fatal("worker exited normally")
	}
	a, b := open(), open()
	status, err := a.Admit(ctx, "order", "pay", order.EventPay())
	if err != nil || status.Sequence != 1 || status.Committed {
		t.Fatal(status, err)
	}
	if _, err := a.Admit(ctx, "order", "pay", order.EventRefund()); !errors.Is(err, sqliteoutbox.ErrCommandReuse) {
		t.Fatal(err)
	}
	if _, err := a.ApplyOnce(ctx, "order", "ship", 0, order.EventShip()); !errors.Is(err, sqliteoutbox.ErrCommandPending) {
		t.Fatal(err)
	}
	if _, err := b.ApplyOnce(ctx, "order", "later", 0, order.EventCancel()); !errors.Is(err, sqliteoutbox.ErrCommandPending) {
		t.Fatal("direct ID overtook queue", err)
	}
	if err := a.Apply(ctx, "order", 0, order.EventCancel()); !errors.Is(err, sqliteoutbox.ErrCommandPending) {
		t.Fatal("direct order overtook queue", err)
	}
	db := a.Outbox.DB()
	if _, err = db.Exec(`CREATE TRIGGER interrupt_head BEFORE INSERT ON command_receipts BEGIN SELECT RAISE(ABORT,'fail receipt'); END`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.ConsumeNext(ctx, "order"); err == nil {
		t.Fatal("injected failure committed")
	}
	if got, found, err := b.LookupCommand(ctx, "order", "pay"); err != nil || !found || got != status || got.Outcome != sqliteoutbox.OutcomePending {
		t.Fatal(got, found, err)
	}
	var pending, intents, receipts int
	if err = db.QueryRow("SELECT (SELECT count(*) FROM command_admissions WHERE pending=1),(SELECT count(*) FROM outbox),(SELECT count(*) FROM command_receipts)").Scan(&pending, &intents, &receipts); err != nil {
		t.Fatal(err)
	}
	snap, err := a.Load(ctx, "order")
	if err != nil || snap.Version != 0 || snap.State != order.Initial() || pending != 2 || receipts != 0 || intents != 0 {
		t.Fatal(snap, pending, receipts, intents, err)
	}
	if _, err = db.Exec("DROP TRIGGER interrupt_head"); err != nil {
		t.Fatal(err)
	}

	type commit struct {
		admission sqliteoutbox.Admission
		ok        bool
		err       error
	}
	results := make(chan commit, 2)
	start := make(chan struct{})
	for _, worker := range []*durable.Store{a, b} {
		go func() { <-start; x, ok, err := worker.ConsumeNext(ctx, "order"); results <- commit{x, ok, err} }()
	}
	close(start)
	want := map[string]int64{"pay": 1, "ship": 2}
	for range 2 {
		r := <-results
		x := r.admission
		if r.err != nil || !r.ok || !x.Committed || x.Sequence != want[x.CommandID] || x.Version != x.Sequence {
			t.Fatal(r)
		}
		delete(want, x.CommandID)
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
	if _, ok, err := b.ConsumeNext(ctx, "order"); ok || err != nil {
		t.Fatal(ok, err)
	}
	snap, err = a.Load(ctx, "order")
	if err != nil || snap.Version != 2 || snap.State != order.StateShipped() {
		t.Fatal(snap, err)
	}
	status, err = b.Admit(ctx, "order", "pay", order.EventPay())
	if err != nil || !status.Committed || status.Sequence != 1 || status.Version != 1 {
		t.Fatal(status, err)
	}
	if _, err = b.Admit(ctx, "order", "ship", order.EventDeliver()); !errors.Is(err, sqliteoutbox.ErrCommandReuse) {
		t.Fatal(err)
	}
	if err = db.QueryRow("SELECT (SELECT count(*) FROM command_receipts),(SELECT count(*) FROM outbox)").Scan(&receipts, &intents); err != nil || receipts != 2 || intents != 2 {
		t.Fatal(receipts, intents, err)
	}
	rows, err := db.Query(`SELECT o.upload_id,o.version,o.action_index,o.kind,r.command_id FROM outbox o
      JOIN command_receipts r ON r.upload_id=o.upload_id AND r.version=o.version ORDER BY o.upload_id,o.version,o.action_index`)
	if err != nil {
		t.Fatal(err)
	}
	for i, kind := range []string{order.ActionCharge().String(), order.ActionDispatch().String()} {
		if !rows.Next() {
			rows.Close()
			t.Fatalf("missing durable intent %d", i)
		}
		var id sqliteoutbox.ActionID
		var got, command string
		if err := rows.Scan(&id.InstanceID, &id.Version, &id.Index, &got, &command); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		if id != (sqliteoutbox.ActionID{InstanceID: "order", Version: int64(i + 1), Index: 0}) || got != kind || command != []string{"pay", "ship"}[i] {
			rows.Close()
			t.Fatal(id, got)
		}
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	var delivered []string
	for range intents {
		ok, err := a.Outbox.DeliverNext(ctx, "order", func(_ context.Context, d sqliteoutbox.Delivery[durable.Amount]) error {
			delivered = append(delivered, d.Kind)
			return nil
		})
		if !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	if !slices.Equal(delivered, []string{order.ActionCharge().String(), order.ActionDispatch().String()}) {
		t.Fatal(delivered)
	}
	// A previously committed synchronous command keeps its receipt when a caller
	// later retries through admission. Its two intents retain their original order.
	if v, err := a.ApplyOnce(ctx, "order", "deliver", 2, order.EventDeliver()); err != nil || v != 3 {
		t.Fatal(v, err)
	}
	if x, err := b.Admit(ctx, "order", "deliver", order.EventDeliver()); err != nil || !x.Committed || x.Version != 3 || x.Sequence != 3 {
		t.Fatal(x, err)
	}
	if _, ok, err := b.ConsumeNext(ctx, "order"); ok || err != nil {
		t.Fatal(ok, err)
	}
	for index, kind := range []string{order.ActionConfirm().String(), order.ActionCloseOrder().String()} {
		ok, err := b.Outbox.DeliverNext(ctx, "order", func(_ context.Context, d sqliteoutbox.Delivery[durable.Amount]) error {
			if d.Kind != kind || d.ID.Version != 3 || d.ID.Index != index {
				return fmt.Errorf("delivery %d: %+v", index, d)
			}
			return nil
		})
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	if err := a.Create(ctx, "other", 200); err != nil {
		t.Fatal(err)
	}
	if x, err := a.Admit(ctx, "other", "pay", order.EventCancel()); err != nil || x.Sequence != 1 || x.Committed {
		t.Fatal(x, err)
	}
}
