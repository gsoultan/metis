// Package mapping resolves a step's mapping of names to values.
//
// Shared by every step that maps variables — a decision's inputs and outputs,
// and the parameters a connector step hands its connector — so a mapping means
// the same thing wherever it is written. Two copies of this are how one of them
// starts accepting FEEL and the other does not.
package mapping

import (
	"errors"
	"fmt"

	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/server/domains/logic/feel"
)

// Resolve turns a mapping of target name → source into concrete values.
//
// A source was previously a variable name and nothing else, so a mapping could
// rename a value and no more: computing `total` from `price` and `quantity`
// meant adding a script task beside the decision purely to do the arithmetic.
// A source is now a FEEL expression, which subsumes the old behaviour — a bare
// name is still a variable reference — and adds everything else:
// `price * quantity`, `applicant.address.city`, `sum(items.price)`.
//
// A source that resolves to nothing is omitted rather than written as null,
// which is what the name-only version did: mapping an absent variable left the
// target unset instead of setting it to nothing.
func Resolve(mapping map[string]any, source map[string]any) map[string]any {
	out := make(map[string]any, len(mapping))
	for target, expression := range mapping {
		text, isText := expression.(string)
		if !isText {
			// A non-string source is a constant the author wrote into the
			// mapping; pass it through untouched.
			out[target] = expression
			continue
		}

		// The plain-name case first: it is the common one, it cannot fail, and
		// it keeps a variable whose name is also a FEEL keyword working.
		if value, ok := source[text]; ok {
			out[target] = value
			continue
		}

		value, err := feel.Evaluate(text, source)
		if err != nil {
			log.Warn().
				Err(err).
				Str("target", target).
				Str("expression", text).
				Msg("Mapping expression could not be evaluated; the target is left unset")
			continue
		}
		if value.IsNull() {
			continue
		}
		out[target] = value.ToAny()
	}
	return out
}

// ResolveOutputs turns a mapping of target name → source into what a step
// keeps of its answer, with every target present.
//
// Resolve leaves out a target whose source resolves to nothing, which is right
// for what a step is sent and wrong for what it keeps: a process that comes
// round to the same step again still holds the previous pass's value under
// that name, and the step after it reads an answer this pass never gave. Here
// a source that resolves to nothing sets its target to nil, so what follows
// reads "no answer" and not an old one.
//
// A source that cannot be evaluated is reported, and its target is nil as
// well. The values are returned with the error because a caller whose step
// has already acted on the outside world cannot fail it without acting twice.
func ResolveOutputs(mapping map[string]any, source map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(mapping))
	var failures []error
	for target, expression := range mapping {
		text, isText := expression.(string)
		if !isText {
			out[target] = expression
			continue
		}
		if value, ok := source[text]; ok {
			out[target] = value
			continue
		}
		out[target] = nil
		value, err := feel.Evaluate(text, source)
		if err != nil {
			failures = append(failures, fmt.Errorf("%q, kept as %q: %w", text, target, err))
			continue
		}
		if !value.IsNull() {
			out[target] = value.ToAny()
		}
	}
	return out, errors.Join(failures...)
}
