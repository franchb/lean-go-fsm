module example.org/guard-executor

go 1.27.4

require (
	example.org/policy v0.0.0
	github.com/franchb/lean-go-fsm v0.0.0
)

replace example.org/policy => ../rules

replace github.com/franchb/lean-go-fsm => ../..
