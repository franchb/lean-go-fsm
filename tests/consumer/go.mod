module example.org/fsm-consumer

go 1.27.4

require (
	github.com/franchb/lean-go-fsm v0.0.0
	github.com/looplab/fsm v1.0.3
	github.com/mattn/go-sqlite3 v1.14.53
)

replace github.com/franchb/lean-go-fsm => ../..
