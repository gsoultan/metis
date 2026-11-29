package mapping

import (
	"testing"
)

// TestResolveMapping covers the third surface of Phase 2.2. A mapping source
// used to be a variable name and nothing else, so computing a value meant
// adding a script task beside the decision purely to do arithmetic.
func TestResolveMapping(t *testing.T) {
	source := map[string]any{
		"price":    10.0,
		"quantity": 3.0,
		"customer": map[string]any{"country": "GB"},
		"items": []any{
			map[string]any{"price": 10.0},
			map[string]any{"price": 5.0},
		},
	}

	tests := []struct {
		name    string
		mapping map[string]any
		want    map[string]any
	}{
		{
			name:    "a bare name is still a plain rename",
			mapping: map[string]any{"unitPrice": "price"},
			want:    map[string]any{"unitPrice": 10.0},
		},
		{
			name:    "arithmetic, which previously needed a script task",
			mapping: map[string]any{"total": "price * quantity"},
			want:    map[string]any{"total": 30.0},
		},
		{
			name:    "a property path",
			mapping: map[string]any{"country": "customer.country"},
			want:    map[string]any{"country": "GB"},
		},
		{
			name:    "an aggregate over a list",
			mapping: map[string]any{"basket": "sum(items.price)"},
			want:    map[string]any{"basket": 15.0},
		},
		{
			name:    "a non-string source is a constant",
			mapping: map[string]any{"flag": true},
			want:    map[string]any{"flag": true},
		},
		{
			// The name-only version left an absent variable unset rather than
			// writing null, and that behaviour is preserved.
			name:    "an absent source leaves the target unset",
			mapping: map[string]any{"missing": "nothingHere"},
			want:    map[string]any{},
		},
		{
			name:    "a broken expression leaves the target unset rather than failing the node",
			mapping: map[string]any{"broken": "price *"},
			want:    map[string]any{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Resolve(tc.mapping, source)

			if len(got) != len(tc.want) {
				t.Fatalf("Resolve = %v, want %v", got, tc.want)
			}
			for key, want := range tc.want {
				if got[key] != want {
					t.Errorf("%s = %v, want %v", key, got[key], want)
				}
			}
		})
	}
}

// TestResolveMappingPrefersAVariableOverAnExpression keeps a variable whose
// name collides with FEEL syntax working: the plain lookup is tried first.
func TestResolveMappingPrefersAVariableOverAnExpression(t *testing.T) {
	source := map[string]any{"true": "not a boolean"}
	got := Resolve(map[string]any{"x": "true"}, source)
	if got["x"] != "not a boolean" {
		t.Errorf(`x = %v, want the variable named "true" rather than the FEEL literal`, got["x"])
	}
}

// A name the answer does not hold is kept as nothing, not left out: the
// previous pass's value under that name must not outlive this pass's answer.
func TestResolveOutputsKeepsEveryTarget(t *testing.T) {
	answer := map[string]any{"level": "manager", "order": map[string]any{"total": float64(40)}}
	got, err := ResolveOutputs(map[string]any{
		"approvalLevel": "level",
		"total":         "order.total",
		"approver":      "aprover", // not in the answer
		"fixed":         float64(7),
	}, answer)
	if err != nil {
		t.Fatalf("ResolveOutputs: %v", err)
	}
	want := map[string]any{"approvalLevel": "manager", "total": float64(40), "approver": nil, "fixed": float64(7)}
	if len(got) != len(want) {
		t.Fatalf("ResolveOutputs = %v, want %v", got, want)
	}
	for name, value := range want {
		held, present := got[name]
		if !present || held != value {
			t.Errorf("%s = %#v (present %v), want %#v", name, held, present, value)
		}
	}
}

// A source that cannot be evaluated is reported, with its target named, and
// the target is still present and empty.
func TestResolveOutputsReportsASourceItCannotEvaluate(t *testing.T) {
	got, err := ResolveOutputs(map[string]any{"total": "price * * 2"}, map[string]any{"price": float64(3)})
	if err == nil {
		t.Fatal("ResolveOutputs returned no error for an expression that does not parse")
	}
	if held, present := got["total"]; !present || held != nil {
		t.Errorf("total = %#v (present %v), want it present and empty", held, present)
	}
}
