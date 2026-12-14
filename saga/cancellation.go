package saga

// Outstanding identifies the one forward operation whose outcome is still
// unknown when cancellation commits. Undo is its unique compensation key.
type Outstanding struct {
	Key  string
	Undo string
}

// Cancellation is portable snapshot data for a serial workflow. Record unique
// compensation keys in confirmation order. On cancellation stop issuing new
// forward work and retain the outstanding operation, if any, until settled.
// Persist every change with the workflow decision.
type Cancellation struct {
	Confirmed []string
	Undone    []string
	Waiting   *Outstanding `json:",omitempty"`
}

// Settle resolves a matching operation once. Only a definitive success adds
// work to the stack. Leave uncertain outcomes pending.
func (c *Cancellation) Settle(key string, success bool) bool {
	if c.Waiting == nil || c.Waiting.Key != key {
		return false
	}
	if success {
		c.Confirmed = append(c.Confirmed, c.Waiting.Undo)
	}
	c.Waiting = nil
	return true
}

// Next returns the most recently confirmed outstanding compensation.
// While Waiting is set even earlier compensations must wait.
func (c Cancellation) Next() (string, bool) {
	i := len(c.Confirmed) - 1 - len(c.Undone)
	if c.Waiting != nil || i < 0 {
		return "", false
	}
	return c.Confirmed[i], true
}

// Ack advances only the matching compensation after external success.
func (c *Cancellation) Ack(key string) bool {
	if next, ok := c.Next(); !ok || next != key {
		return false
	}
	c.Undone = append(c.Undone, key)
	return true
}

// Complete distinguishes a drained stack from an unresolved operation.
func (c Cancellation) Complete() bool {
	return c.Waiting == nil && len(c.Undone) == len(c.Confirmed)
}
