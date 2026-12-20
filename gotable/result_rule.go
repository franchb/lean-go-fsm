package gotable

import "fmt"

// RequiresResult permits action only after the named handled event and reply.
func RequiresResult[A, E ~string](action A, event E, result string) Property {
	p := RequiresBefore(action, event)
	p.Result = &result
	return p
}

// ConsumesResult grants one use only when the trigger returns result.
// A handled revoke still clears the grant before its actions.
func ConsumesResult[A, E ~string](action A, grant E, result string, revoke E) Property {
	p := Consumes(action, grant, revoke)
	p.Result = &result
	return p
}

// AfterResult starts an obligation only on a matching handled reply.
func AfterResult[E ~string](event E, result string, rule ProgressRule) ProgressRule {
	rule = After(event, rule)
	rule.Result = &result
	return rule
}

func (t Table[S, E, A]) validateOutcome(event, result string) error {
	for _, o := range t.Outcomes {
		if string(o.Event) == event && o.Result == result {
			return nil
		}
	}
	return fmt.Errorf("no declared result %q on %q", result, event)
}
