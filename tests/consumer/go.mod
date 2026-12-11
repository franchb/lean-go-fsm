module example.org/fsm-consumer

go 1.27.4

require (
	github.com/franchb/lean-go-fsm v0.0.0
	github.com/looplab/fsm v1.0.3
)

require github.com/mattn/go-sqlite3 v1.14.53 // indirect

replace github.com/franchb/lean-go-fsm => ../..
