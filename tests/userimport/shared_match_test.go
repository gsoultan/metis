package userimport_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/userimport"
)

// sharedFromAcme is two people Acme shares with the organization importing:
// ada, whom an earlier import linked to the organization's id "G-7" and its
// address ada@globex.test, and bo, not linked yet.
func sharedFromAcme() []entities.SharedPerson {
	acme := entities.OrganizationRef{ID: uuid.New(), Name: "Acme"}
	return []entities.SharedPerson{
		{ID: uuid.New(), Username: "ada", DisplayName: "Ada Lovelace", Email: "ada@acme.test", Active: true, From: acme,
			ExternalID: "G-7", OrganizationEmail: "ada@globex.test"},
		{ID: uuid.New(), Username: "bo", DisplayName: "Bo", Email: "bo@acme.test", Active: true, From: acme},
	}
}

// TestARowFindsASharedPersonByWhatTheOrganizationRecorded: a row reaches a
// shared person, with no question, only by what the organization itself
// recorded for them: its ID for them, then its email for them. It lands
// under their username.
func TestARowFindsASharedPersonByWhatTheOrganizationRecorded(t *testing.T) {
	cases := []struct {
		name    string
		row     userimport.Row
		by      string
		differs string
	}{
		{name: "by your ID, renamed and readdressed in the source",
			row: userimport.Row{Line: 2, Username: "ada.l", ExternalID: "G-7", Email: "a.lovelace@globex.test", Active: true},
			by:  "your ID G-7", differs: "username"},
		{name: "by your email for them, any case, with another name",
			row: userimport.Row{Line: 2, Username: "ada", Email: " ADA@globex.test", DisplayName: "A. Lovelace", Active: true},
			by:  "your email for them", differs: "name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := userimport.MatchShared(sharedFromAcme(), nil, []userimport.Row{c.row}, nil)
			if len(plan.Conflicts) != 0 || len(plan.Questions) != 0 || len(plan.Rest) != 0 || len(plan.Matches) != 1 {
				t.Fatalf("plan %+v, want one match", plan)
			}
			m := plan.Matches[0]
			if m.Row.Username != "ada" || strings.Join(m.Differs, ", ") != c.differs {
				t.Fatalf("match %+v, want ada differing in %q", m, c.differs)
			}
			if !strings.Contains(m.Detail(), "shared from Acme, matched by "+c.by) {
				t.Fatalf("detail %q, want matched by %s", m.Detail(), c.by)
			}
		})
	}
}

// TestAUsernameOrHomeEmailIsOnlyAHint: each organization has its own address
// for somebody, and one name can be two people, so a username or a home
// email in common makes a question, never a match.
func TestAUsernameOrHomeEmailIsOnlyAHint(t *testing.T) {
	cases := []struct {
		name, hint   string
		row          userimport.Row
		sameUsername bool
	}{
		{name: "username", hint: "username", sameUsername: true,
			row: userimport.Row{Line: 2, Username: "bo", Email: "bo@globex.test", Active: true}},
		{name: "home email", hint: "email",
			row: userimport.Row{Line: 2, Username: "bobby", Email: "BO@acme.test", Active: true}},
		{name: "both", hint: "username and email", sameUsername: true,
			row: userimport.Row{Line: 2, Username: "Bo", Email: "bo@acme.test", Active: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := userimport.MatchShared(sharedFromAcme(), nil, []userimport.Row{c.row}, nil)
			if len(plan.Matches) != 0 || len(plan.Rest) != 0 || len(plan.Conflicts) != 0 || len(plan.Questions) != 1 {
				t.Fatalf("plan %+v, want one question", plan)
			}
			q := plan.Questions[0]
			candidate := q.Candidate()
			if q.Hint != c.hint || candidate.Username != "bo" || candidate.From.Name != "Acme" || candidate.SameUsername != c.sameUsername {
				t.Fatalf("question %+v, candidate %+v; want bo by %s", q, candidate, c.hint)
			}
			if !strings.Contains(q.Detail(), "same "+c.hint+" as Bo, shared from Acme") {
				t.Fatalf("detail %q", q.Detail())
			}
		})
	}
}

// TestAnAnswerDecidesAQuestion: "yes" links the row to the person it was
// offered; "no" makes it somebody new, unless the username is theirs; an
// answer about somebody else leaves the question open.
func TestAnAnswerDecidesAQuestion(t *testing.T) {
	shared := sharedFromAcme()
	bo := shared[1].ID
	byEmail := userimport.Row{Line: 2, Username: "bobby", Email: "bo@acme.test", Active: true}
	byName := userimport.Row{Line: 2, Username: "bo", Email: "bo@globex.test", Active: true}

	yes := userimport.MatchShared(shared, nil, []userimport.Row{byEmail}, []entities.SharedConfirmation{{Username: "Bobby", PersonID: bo, Same: true}})
	if len(yes.Matches) != 1 || yes.Matches[0].Row.Username != "bo" || !strings.Contains(yes.Matches[0].Detail(), "matched by your confirmation") {
		t.Fatalf("yes: %+v, want bobby linked to bo", yes)
	}

	no := userimport.MatchShared(shared, nil, []userimport.Row{byEmail}, []entities.SharedConfirmation{{Username: "bobby", PersonID: bo}})
	if len(no.Rest) != 1 || len(no.Matches) != 0 || len(no.Questions) != 0 {
		t.Fatalf("no: %+v, want bobby left to Plan as somebody new", no)
	}

	sameName := userimport.MatchShared(shared, nil, []userimport.Row{byName}, []entities.SharedConfirmation{{Username: "bo", PersonID: bo}})
	if len(sameName.Conflicts) != 1 || !strings.Contains(sameName.Conflicts[0].Reason, "tasks name people by username") {
		t.Fatalf("no, same username: %+v, want it refused", sameName)
	}

	other := userimport.MatchShared(shared, nil, []userimport.Row{byEmail}, []entities.SharedConfirmation{{Username: "bobby", PersonID: shared[0].ID, Same: true}})
	if len(other.Questions) != 1 || len(other.Matches) != 0 {
		t.Fatalf("an answer about ada: %+v, want bobby still asked about", other)
	}
}

// TestTheOrganizationsOwnPeopleComeFirst: a row that is one of the
// organization's own, by external ID or username, is theirs even when its
// email is a shared person's.
func TestTheOrganizationsOwnPeopleComeFirst(t *testing.T) {
	own := []entities.WorkflowUser{{Username: "ada2", ExternalID: "E-1"}}
	plan := userimport.MatchShared(sharedFromAcme(), own, []userimport.Row{
		{Line: 2, Username: "ada2", Email: "ada@globex.test", Active: true},
		{Line: 3, Username: "someone", ExternalID: "E-1", Email: "bo@acme.test", Active: true},
	}, nil)
	if len(plan.Matches) != 0 || len(plan.Questions) != 0 || len(plan.Rest) != 2 || len(plan.Conflicts) != 0 {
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
		{name: "home email of one, username of another",
			rows:   []userimport.Row{{Line: 2, Username: "bo", Email: "ada@acme.test"}},
			reason: "the email is \"ada\"'s"},
		{name: "the username of somebody known by another ID",
			rows:   []userimport.Row{{Line: 2, Username: "ada", ExternalID: "G-8"}},
			reason: "knows by ID \"G-7\""},
		{name: "your email for somebody known by another ID",
			rows:   []userimport.Row{{Line: 2, Username: "x", ExternalID: "G-8", Email: "ada@globex.test"}},
			reason: "knows by ID \"G-7\""},
		{name: "two rows, one person",
			rows:   []userimport.Row{{Line: 2, Username: "ada.l", ExternalID: "G-7"}, {Line: 3, Username: "lovelace", Email: "ada@globex.test"}},
			reason: "already matched by line 2"},
		{name: "an own person renamed to a shared name",
			rows:   []userimport.Row{{Line: 2, Username: "ada", ExternalID: "E-9"}},
			reason: "username of somebody shared from Acme"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := userimport.MatchShared(sharedFromAcme(), own, c.rows, nil)
			if len(plan.Conflicts) != 1 || !strings.Contains(plan.Conflicts[0].Reason, c.reason) {
				t.Fatalf("conflicts %+v, want one saying %q", plan.Conflicts, c.reason)
			}
		})
	}
}

// TestAHomeEmailOfSomebodyKnownByAnotherIDIsSomebodyNew: a row with its
// own ID and only a shared person's home address, when the organization
// already knows that person by another ID, is most likely somebody else.
func TestAHomeEmailOfSomebodyKnownByAnotherIDIsSomebodyNew(t *testing.T) {
	plan := userimport.MatchShared(sharedFromAcme(), nil, []userimport.Row{{Line: 2, Username: "x", ExternalID: "G-8", Email: "ada@acme.test"}}, nil)
	if len(plan.Rest) != 1 || len(plan.Questions) != 0 || len(plan.Conflicts) != 0 {
		t.Fatalf("plan %+v, want the row left to Plan", plan)
	}
}

// TestAnEmailTwoSharedPeopleHaveHintsAtNeither: an address two shared people
// have says nothing about which of them a row means.
func TestAnEmailTwoSharedPeopleHaveHintsAtNeither(t *testing.T) {
	shared := sharedFromAcme()
	shared[1].Email = shared[0].Email
	plan := userimport.MatchShared(shared, nil, []userimport.Row{{Line: 2, Username: "someone", Email: "ada@acme.test"}}, nil)
	if len(plan.Matches) != 0 || len(plan.Questions) != 0 || len(plan.Rest) != 1 {
		t.Fatalf("plan %+v, want the row left to Plan", plan)
	}
}
