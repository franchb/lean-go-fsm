package checkpoint

import "errors"

// FinalRejection is an authoritative disposition saved for a policy-approved
// disabled command. Revision is the observed workflow version (possibly zero),
// not a new committed decision.
type FinalRejection struct {
	CommandRecord
	State    string
	Revision uint64
	Reason   string
}

// OutcomeRecord must carry exactly one durable outcome.
type OutcomeRecord struct {
	Decision  *CommandRecord
	Rejection *FinalRejection
}

type OutcomeLookup func(workflow, operation string) (OutcomeRecord, error)

// ConfirmOutcome accepts a committed decision or an authorized final
// rejection. A timeout or missing record is never permission to move on.
// Keep using ConfirmCommand for streams requiring a normal decision.
func (r *Reader) ConfirmOutcome(t Ticket, q Command, lookup OutcomeLookup) error {
	return r.ConfirmCommand(t, q, lookup.Verified)
}

// Verified projects a single authorized outcome into durable command evidence.
func (lookup OutcomeLookup) Verified(w, op string) (CommandRecord, error) {
	if lookup == nil {
		return CommandRecord{}, errors.New("checkpoint: missing outcome lookup")
	}

	record, err := lookup(w, op)
	if err != nil {
		return CommandRecord{}, err
	}
	if record.Decision != nil && record.Rejection == nil {
		return *record.Decision, nil
	}
	if x := record.Rejection; record.Decision == nil && x != nil && x.State != "" && x.Reason != "" {
		return x.CommandRecord, nil
	}
	return CommandRecord{}, ErrCommandMismatch
}
