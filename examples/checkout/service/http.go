package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	w "github.com/franchb/lean-go-fsm/workflow"
)

var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,96}$")

type Receipt struct {
	ID        string
	Version   int64
	Committed bool
	Accepted  bool
	Reply     *Reply
}

func respond(out http.ResponseWriter, status int, value any) {
	out.Header().Set("Content-Type", "application/json")
	out.WriteHeader(status)
	_ = json.NewEncoder(out).Encode(value)
}

func failure(out http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.Error(out, "not found", http.StatusNotFound)
	case errors.Is(err, w.ErrReuse):
		http.Error(out, "command ID already used", http.StatusConflict)
	default:
		http.Error(out, "workflow unavailable", http.StatusServiceUnavailable)
	}
}

func receipt(out http.ResponseWriter, r w.Receipt) {
	result := Receipt{ID: r.ID, Version: r.Version, Committed: r.Committed, Accepted: r.Accepted}
	if !r.Committed {
		respond(out, http.StatusAccepted, result)
		return
	}
	reply, err := commands.Response(r)
	if err != nil {
		failure(out, err)
		return
	}
	result.Reply = &reply
	respond(out, http.StatusOK, result)
}

// Handler exposes only client commands. Internal outcomes use a separate
// key namespace and are admitted exclusively by the worker.
func Handler(store w.Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders/{run}", func(out http.ResponseWriter, r *http.Request) {
		run := r.PathValue("run")
		if !identifier.MatchString(run) {
			http.Error(out, "invalid run", 400)
			return
		}
		raw, err := initial()
		if err == nil {
			err = store.Create(r.Context(), run, raw)
		}
		if err != nil {
			if _, _, lookup := store.Load(r.Context(), run); lookup == nil {
				http.Error(out, "run exists", 409)
				return
			}
			failure(out, err)
			return
		}
		out.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /orders/{run}", func(out http.ResponseWriter, r *http.Request) {
		_, raw, err := store.Load(r.Context(), r.PathValue("run"))
		if err != nil {
			failure(out, err)
			return
		}
		s, err := restore(raw)
		if err != nil {
			failure(out, err)
			return
		}
		respond(out, 200, s)
	})
	mux.HandleFunc("POST /orders/{run}/{command}/{id}", func(out http.ResponseWriter, r *http.Request) {
		kind := r.PathValue("command")
		id := r.PathValue("id")
		run := r.PathValue("run")
		if !identifier.MatchString(id) || !identifier.MatchString(run) || (kind != "pay" && kind != "ship" && kind != "cancel") {
			http.Error(out, "invalid command", 400)
			return
		}
		if _, _, err := store.Load(r.Context(), run); err != nil {
			failure(out, err)
			return
		}
		wire, err := commands.Command(command{Kind: kind})
		if err != nil {
			failure(out, err)
			return
		}
		a, err := store.Admit(r.Context(), run, "client-"+id, wire)
		if err != nil {
			failure(out, err)
			return
		}
		a.ID = id
		receipt(out, a)
	})
	mux.HandleFunc("GET /orders/{run}/receipts/{id}", func(out http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		a, err := store.Lookup(r.Context(), r.PathValue("run"), "client-"+id)
		if err != nil {
			failure(out, err)
			return
		}
		a.ID = id
		receipt(out, a)
	})
	mux.HandleFunc("GET /metrics", func(out http.ResponseWriter, r *http.Request) {
		b, err := w.Inspect(r.Context(), store)
		if err != nil {
			failure(out, err)
			return
		}
		respond(out, 200, b)
	})
	return mux
}
