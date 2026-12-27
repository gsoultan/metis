package userimport_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/userimport"
)

// sharedFromAcme is two people Acme shares with the organization importing:
// ada, whom an earlier import linked to the organization's id "G-7", and bo,
// not linked yet.
func sharedFromAcme() []entities.SharedPerson {
	acme := entities.OrganizationRef{ID: uuid.New(), Name: "Acme"}
	return []entities.SharedPerson{
		{ID: uuid.New(), Username: "ada", DisplayName: "Ada Lovelace", Email: "ada@acme.test", Active: true, From: acme, ExternalID: "G-7"},
		{ID: uuid.New(), Username: "bo", DisplayName: "Bo", Email: "bo@acme.test", Active: true, From: acme},
	}
}

// TestARowFindsTheSharedPersonItNames: a row reaches a shared person by the
// id the organization recorded for them, by email, then by username, and
// lands under their username. A row naming nobody shared is left to Plan.
func TestARowFindsTheSharedPersonItNames(t *testing.T) {
	cases := []struct {
		name     string
		row      userimport.Row
		want     string
		by       string
		differs  string
		matchNot bool
	}{
		{name: "by the recorded external ID, renamed in the source",
			row:  userimport.Row{Line: 2, Username: "ada.l", ExternalID: "G-7", Email: "ada@acme.test", Active: true},
			want: "ada", by: "external ID", differs: "username"},
		{name: "by email, any case",
			row:  userimport.Row{Line: 2, Username: "bobby", Email: " BO@acme.test", DisplayName: "Bo", Active: true},
			want: "bo", by: "email", differs: "username"},
		{name: "by username, with another name",
			row:  userimport.Row{Line: 2, Username: "bo", DisplayName: "Robert", Active: false},
			want: "bo", by: "username", differs: "name, active"},
		{name: "nobody shared", row: userimport.Row{Line: 2, Username: "cy", Email: "cy@globex.test", Active: true}, matchNot: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := userimport.MatchShared(sharedFromAcme(), nil, []userimport.Row{c.row})
			if len(plan.Conflicts) != 0 {
				t.Fatalf("conflicts %+v", plan.Conflicts)
			}
			if c.matchNot {
				if len(plan.Matches) != 0 || len(plan.Rest) != 1 {
					t.Fatalf("plan %+v, want the row left to Plan", plan)
				}
				return
			}
			if len(plan.Matches) != 1 || len(plan.Rest) != 0 {
				t.Fatalf("plan %+v, want one match", plan)
			}
			m := plan.Matches[0]
			if m.Row.Username != c.want || m.Person.Username != c.want || m.By != c.by || strings.Join(m.Differs, ", ") != c.differs {
				t.Fatalf("match %+v, want %s by %s differing in %q", m, c.want, c.by, c.differs)
			}
			if !strings.Contains(m.Detail(), "shared from Acme, matched by "+c.by) {
				t.Fatalf("detail %q", m.Detail())
			}
		})
	}
}

// TestTheOrganizationsOwnPeopleComeFirst: a row that is one of the
// organization's own, by external ID or username, is theirs even when its
// email is a shared person's.
func TestTheOrganizationsOwnPeopleComeFirst(t *testing.T) {
	own := []entities.WorkflowUser{{Username: "ada2", ExternalID: "E-1"}}
	plan := userimport.MatchShared(sharedFromAcme(), own, []userimport.Row{
		{Line: 2, Username: "ada2", Email: "ada@acme.test", Active: true},
		{Line: 3, Username: "someone", ExternalID: "E-1", Email: "bo@acme.test", Active: true},
	})
	if len(plan.Matches) != 0 || len(plan.Rest) != 2 || len(plan.Conflicts) != 0 {
		t.Fatalf("plan %+v, want both rows left to Plan", plan)
	}
}

// TestARowThatPointsAtTwoPeopleIsRefused: a row is never guessed between
// two people, and one shared person is reached by one row.
func TestARowThatPointsAtTwoPeopleIsRefused(t *testing.T) {
	own := []entities.WorkflowUser{{Username: "cy", ExternalID: "E-9"}}
	cases := []struct {
		name   string
		rows   []userimport.Row
		reason string
	}{
		{name: "email of one, username of another",
			rows:   []userimport.Row{{Line: 2, Username: "bo", Email: "ada@acme.test"}},
			reason: "the email is \"ada\"'s"},
		{name: "linked to another external ID",
			rows:   []userimport.Row{{Line: 2, Username: "ada", ExternalID: "G-8"}},
			reason: "knows by external ID \"G-7\""},
		{name: "two rows, one person",
			rows:   []userimport.Row{{Line: 2, Username: "bo"}, {Line: 3, Username: "robert", Email: "bo@acme.test"}},
			reason: "already matched by line 2"},
		{name: "an own person renamed to a shared name",
			rows:   []userimport.Row{{Line: 2, Username: "ada", ExternalID: "E-9"}},
			reason: "username of somebody shared from Acme"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := userimport.MatchShared(sharedFromAcme(), own, c.rows)
			if len(plan.Conflicts) != 1 || !strings.Contains(plan.Conflicts[0].Reason, c.reason) {
				t.Fatalf("conflicts %+v, want one saying %q", plan.Conflicts, c.reason)
			}
		})
	}
}

// TestAnEmailTwoSharedPeopleHaveMatchesNeither: an address two shared people
// have says nothing about which of them a row means.
func TestAnEmailTwoSharedPeopleHaveMatchesNeither(t *testing.T) {
	shared := sharedFromAcme()
	shared[1].Email = shared[0].Email
	plan := userimport.MatchShared(shared, nil, []userimport.Row{{Line: 2, Username: "someone", Email: "ada@acme.test"}})
	if len(plan.Matches) != 0 || len(plan.Rest) != 1 {
		t.Fatalf("plan %+v, want the row left to Plan", plan)
	}
}
