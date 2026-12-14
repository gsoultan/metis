package peoplemerge

import (
	"bytes"
	"maps"
	"slices"
	"strings"
)

// Find puts together the records that share an external id, a username or
// an email, transitively: if a shares an email with b and b a username with
// c, all three are one group. Only groups of two or more are returned,
// those with the most records first, then by their first username.
func Find(records []Record) []Group {
	sets := newUnion(len(records))
	reasons := make([]string, len(records))
	for _, key := range []struct {
		reason string
		of     func(Record) string
	}{
		{ByExternalID, func(r Record) string { return strings.TrimSpace(r.ExternalID) }},
		{ByUsername, func(r Record) string { return strings.ToLower(strings.TrimSpace(r.Username)) }},
		{ByEmail, func(r Record) string { return strings.ToLower(strings.TrimSpace(r.Email)) }},
	} {
		first := map[string]int{}
		for i, r := range records {
			k := key.of(r)
			if k == "" {
				continue
			}
			j, seen := first[k]
			if !seen {
				first[k] = i
				continue
			}
			if sets.join(i, j) {
				// The strongest reason wins: keys are walked strongest
				// first, so a reason already set stays.
				root := sets.find(i)
				if reasons[root] == "" {
					reasons[root] = key.reason
				}
			}
		}
	}
	return collect(records, sets, reasons)
}

// collect turns the joined sets into groups.
func collect(records []Record, sets *union, reasons []string) []Group {
	members := map[int][]Record{}
	reasonOf := map[int]string{}
	for i, r := range records {
		root := sets.find(i)
		members[root] = append(members[root], r)
	}
	// A reason was recorded against whichever root a set had when two of
	// its parts were joined; carry every one to the set's final root and
	// keep the strongest.
	for i, reason := range reasons {
		if reason == "" {
			continue
		}
		root := sets.find(i)
		if current, ok := reasonOf[root]; !ok || strength(reason) < strength(current) {
			reasonOf[root] = reason
		}
	}
	var groups []Group
	for root, rs := range members {
		if len(rs) < 2 {
			continue
		}
		slices.SortFunc(rs, func(a, b Record) int { return bytes.Compare(a.ID[:], b.ID[:]) })
		groups = append(groups, Group{Records: rs, Reason: reasonOf[root], Conflicts: conflicts(rs)})
	}
	slices.SortFunc(groups, func(a, b Group) int {
		if len(a.Records) != len(b.Records) {
			return len(b.Records) - len(a.Records)
		}
		return strings.Compare(a.Records[0].Username, b.Records[0].Username)
	})
	return groups
}

func strength(reason string) int {
	switch reason {
	case ByExternalID:
		return 0
	case ByUsername:
		return 1
	default:
		return 2
	}
}

// conflicts lists what the records disagree on. An empty value does not
// disagree: a record with no email says nothing about the email.
func conflicts(records []Record) []string {
	var out []string
	for _, c := range []struct {
		name string
		of   func(Record) string
	}{
		{"username", func(r Record) string { return r.Username }},
		{"email", func(r Record) string { return strings.ToLower(r.Email) }},
		{"external_id", func(r Record) string { return r.ExternalID }},
		{"display_name", func(r Record) string { return r.DisplayName }},
	} {
		if differ(records, c.of) {
			out = append(out, c.name)
		}
	}
	keys := map[string]bool{}
	for _, r := range records {
		for k := range r.Fields {
			keys[k] = true
		}
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		if differ(records, func(r Record) string { return r.Fields[k] }) {
			out = append(out, "field:"+k)
		}
	}
	return out
}

func differ(records []Record, of func(Record) string) bool {
	seen := ""
	for _, r := range records {
		v := of(r)
		if v == "" {
			continue
		}
		if seen != "" && v != seen {
			return true
		}
		seen = v
	}
	return false
}

// union is a disjoint-set over record positions.
type union struct{ parent []int }

func newUnion(n int) *union {
	u := &union{parent: make([]int, n)}
	for i := range u.parent {
		u.parent[i] = i
	}
	return u
}

func (u *union) find(i int) int {
	for u.parent[i] != i {
		u.parent[i] = u.parent[u.parent[i]]
		i = u.parent[i]
	}
	return i
}

// join puts i and j in one set, and says whether they were apart.
func (u *union) join(i, j int) bool {
	a, b := u.find(i), u.find(j)
	if a == b {
		return false
	}
	u.parent[a] = b
	return true
}
