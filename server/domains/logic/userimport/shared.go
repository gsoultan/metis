package userimport

import (
	"fmt"
	"strings"

	"github.com/gsoultan/metis/server/domains/entities"
)

// OutcomeShared lands a row on somebody another organization shares with the
// project's organization. Who they are stays with their home organization;
// the row puts them on the project's list and in its groups.
const OutcomeShared Outcome = "shared"

// The ways a row can be matched to a shared person, as a report names them.
const (
	matchedByExternalID = "external ID"
	matchedByEmail      = "email"
	matchedByUsername   = "username"
)

// SharedMatch is a row that names a person shared with the organization.
type SharedMatch struct {
	// Row is the row as the source gave it, but under the shared person's
	// username: that is the name tasks, groups and placement know them by.
	Row    Row
	Person entities.SharedPerson
	// By says how the row was matched: external ID, email or username.
	By string
	// Differs names what the row says differently from their home record:
	// username, name, email, active.
	Differs []string
}

// SharedPlan splits a source's rows into the ones that name shared people
// and the rest, which Plan decides as before.
type SharedPlan struct {
	Matches []SharedMatch
	Rest    []Row
	// Conflicts are rows that point at a shared person in a way that cannot
	// be applied, each with why.
	Conflicts []Problem
}

// sharedIndex finds shared people the ways a row can name them.
type sharedIndex struct {
	byLink, byUsername map[string]*entities.SharedPerson
	// byEmail holds an email only one shared person has: one two people
	// share names neither.
	byEmail map[string]*entities.SharedPerson
	// ownExternal and ownUsername are the organization's own people, which
	// a row reaches first.
	ownExternal, ownUsername map[string]bool
}

// MatchShared decides which rows name people other organizations share with
// the project's organization, so an import reaches them instead of making a
// second record of them.
//
// The organization's own people come first: a row whose external ID or
// username is one of theirs is theirs, and Plan decides it. Of the rest, a
// row is matched to a shared person by the external ID an earlier import
// recorded for them, then by email, then by username. Only accepted shares
// are passed in, so a row never reaches somebody not shared with the
// organization. A row that matches nobody is somebody new.
func MatchShared(shared []entities.SharedPerson, own []entities.WorkflowUser, rows []Row) SharedPlan {
	if len(shared) == 0 {
		return SharedPlan{Rest: rows}
	}
	index := indexShared(shared, own)
	claimedBy := map[*entities.SharedPerson]int{}
	var plan SharedPlan
	for _, row := range rows {
		person, by, reason := index.match(row)
		switch {
		case reason != "":
			plan.Conflicts = append(plan.Conflicts, Problem{Line: row.Line, Username: row.Username, Reason: reason})
		case person == nil:
			plan.Rest = append(plan.Rest, row)
		case claimedBy[person] != 0:
			plan.Conflicts = append(plan.Conflicts, Problem{Line: row.Line, Username: row.Username,
				Reason: fmt.Sprintf("%q, shared from %s, is already matched by line %d", person.Username, person.From.Name, claimedBy[person])})
		default:
			claimedBy[person] = row.Line
			plan.Matches = append(plan.Matches, matchOf(row, person, by))
		}
	}
	return plan
}

func indexShared(shared []entities.SharedPerson, own []entities.WorkflowUser) sharedIndex {
	index := sharedIndex{
		byLink: map[string]*entities.SharedPerson{}, byUsername: map[string]*entities.SharedPerson{},
		byEmail: map[string]*entities.SharedPerson{}, ownExternal: map[string]bool{}, ownUsername: map[string]bool{},
	}
	emails := map[string]int{}
	for i := range shared {
		person := &shared[i]
		index.byUsername[person.Username] = person
		if person.ExternalID != "" {
			index.byLink[person.ExternalID] = person
		}
		if email := emailKey(person.Email); email != "" {
			emails[email]++
			index.byEmail[email] = person
		}
	}
	for email, n := range emails {
		if n > 1 {
			delete(index.byEmail, email)
		}
	}
	for _, person := range own {
		index.ownUsername[person.Username] = true
		if person.ExternalID != "" {
			index.ownExternal[person.ExternalID] = true
		}
	}
	return index
}

// match finds the shared person a row names, and how; or says why a row
// that points at one cannot be applied.
func (x sharedIndex) match(row Row) (*entities.SharedPerson, string, string) {
	if row.ExternalID != "" && x.ownExternal[row.ExternalID] {
		if named := x.byUsername[row.Username]; named != nil && !x.ownUsername[row.Username] {
			// One of the organization's own, renamed in the source to the
			// name of somebody shared with it: two people of one name.
			return nil, "", fmt.Sprintf("%q is the username of somebody shared from %s", row.Username, named.From.Name)
		}
		return nil, "", ""
	}
	if person := x.byLink[row.ExternalID]; row.ExternalID != "" && person != nil {
		return person, matchedByExternalID, ""
	}
	if x.ownUsername[row.Username] {
		return nil, "", ""
	}
	byEmail, byUsername := x.byEmail[emailKey(row.Email)], x.byUsername[row.Username]
	if byEmail != nil && byUsername != nil && byEmail != byUsername {
		return nil, "", fmt.Sprintf("the email is %q's, shared from %s, but the username is %q's, shared from %s",
			byEmail.Username, byEmail.From.Name, byUsername.Username, byUsername.From.Name)
	}
	person, by := byEmail, matchedByEmail
	if person == nil {
		person, by = byUsername, matchedByUsername
	}
	if person == nil {
		return nil, "", ""
	}
	if row.ExternalID != "" && person.ExternalID != "" && person.ExternalID != row.ExternalID {
		return nil, "", fmt.Sprintf("the %s is %q's, shared from %s, whom the organization knows by external ID %q",
			by, person.Username, person.From.Name, person.ExternalID)
	}
	return person, by, ""
}

// matchOf is a row landing on a shared person: under their username, with
// what it says differently from who they are at home.
func matchOf(row Row, person *entities.SharedPerson, by string) SharedMatch {
	var differs []string
	if row.Username != person.Username {
		differs = append(differs, "username")
	}
	if row.DisplayName != "" && row.DisplayName != person.DisplayName {
		differs = append(differs, "name")
	}
	if row.Email != "" && emailKey(row.Email) != emailKey(person.Email) {
		differs = append(differs, "email")
	}
	if row.Active != person.Active {
		differs = append(differs, "active")
	}
	row.Username = person.Username
	return SharedMatch{Row: row, Person: *person, By: by, Differs: differs}
}

// Detail says, in words, what importing a matched row does.
func (m SharedMatch) Detail() string {
	detail := fmt.Sprintf("shared from %s, matched by %s", m.Person.From.Name, m.By)
	if note := m.Note(); note != "" {
		detail += "; " + note
	}
	return detail
}

// Note says what of the row was not applied, or is empty when the row says
// nothing their home organization does not.
func (m SharedMatch) Note() string {
	var notes []string
	if len(m.Differs) > 0 {
		notes = append(notes, fmt.Sprintf("the %s differs from their record in %s, which decides it; change it there",
			strings.Join(m.Differs, ", "), m.Person.From.Name))
	}
	if len(m.Row.Fields) > 0 {
		notes = append(notes, "their fields are not kept here yet, so the row's were not set")
	}
	return strings.Join(notes, "; ")
}

func emailKey(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
