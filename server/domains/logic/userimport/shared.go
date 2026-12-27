package userimport

import (
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// OutcomeShared lands a row on somebody another organization shares with the
// project's organization. Who they are stays with their home organization;
// the row puts them on the project's list and in its groups.
const OutcomeShared Outcome = "shared"

// OutcomeConfirm is a row that may be somebody shared with the organization:
// it has their username or email, and nothing the organization recorded for
// them. Across organizations that is a hint and never a match, so the row is
// left out until an administrator says whether it is that person.
const OutcomeConfirm Outcome = "confirm"

// The ways a row can be matched to a shared person, as a report names them.
const (
	matchedByExternalID = "your ID"
	matchedByOwnEmail   = "your email for them"
	matchedByConfirming = "your confirmation"
)

// The hints that make a row worth asking about.
const (
	hintUsername = "username"
	hintEmail    = "email"
	hintBoth     = "username and email"
)

// SharedMatch is a row that names a person shared with the organization.
type SharedMatch struct {
	// Row is the row as the source gave it, but under the shared person's
	// username: that is the name tasks, groups and placement know them by.
	Row    Row
	Person entities.SharedPerson
	// By says how the row was matched: by the organization's ID for them,
	// its email for them, or an administrator's confirmation.
	By string
	// Differs names what the row says differently from their home record:
	// username, name, active. Not the email: each organization keeps its own.
	Differs []string
}

// SharedQuestion is a row that may be a shared person, to be confirmed.
type SharedQuestion struct {
	Row    Row
	Person entities.SharedPerson
	// Hint is what the row has in common with them.
	Hint string
}

// Candidate is the person a question offers, as a check reports it.
func (q SharedQuestion) Candidate() entities.SharedCandidate {
	return entities.SharedCandidate{
		ID: q.Person.ID, Username: q.Person.Username, DisplayName: q.Person.DisplayName,
		Email: q.Person.Email, From: q.Person.From, Hint: q.Hint,
		SameUsername: strings.EqualFold(q.Row.Username, q.Person.Username),
	}
}

// Detail says, in words, why the row is asked about.
func (q SharedQuestion) Detail() string {
	name := q.Person.DisplayName
	if name == "" {
		name = q.Person.Username
	}
	return fmt.Sprintf("same %s as %s, shared from %s; confirm whether this is them", q.Hint, name, q.Person.From.Name)
}

// SharedPlan splits a source's rows into the ones that name shared people,
// the ones that may, and the rest, which Plan decides as before.
type SharedPlan struct {
	Matches []SharedMatch
	// Questions are the rows left out until somebody confirms them.
	Questions []SharedQuestion
	Rest      []Row
	// Conflicts are rows that point at a shared person in a way that cannot
	// be applied, each with why.
	Conflicts []Problem
}

// sharedIndex finds shared people the ways a row can name them.
type sharedIndex struct {
	byLink, byOwnEmail, byUsername map[string]*entities.SharedPerson
	// byEmail holds a home email only one shared person has: one two people
	// share names neither.
	byEmail map[string]*entities.SharedPerson
	// ownExternal and ownUsername are the organization's own people, which
	// a row reaches first.
	ownExternal, ownUsername map[string]bool
}

// answerKey finds a confirmation by the row it answers and the person it
// was offered.
type answerKey struct {
	username string
	person   uuid.UUID
}

// MatchShared decides which rows name people other organizations share with
// the project's organization, so an import reaches them instead of making a
// second record of them.
//
// The organization's own people come first: a row whose external ID or
// username is one of theirs is theirs, and Plan decides it. Of the rest, a
// row is matched to a shared person only by what the organization itself
// recorded for them: its ID for them, then its email for them. A username or
// a home email in common is a hint, not a match, because one person has
// another address in each organization and one name can be two people: the
// row becomes a question unless answers confirm it, or say it is somebody
// else. Only accepted shares are passed in, so a row never reaches somebody
// not shared with the organization. A row that matches nobody is new.
func MatchShared(shared []entities.SharedPerson, own []entities.WorkflowUser, rows []Row, answers []entities.SharedConfirmation) SharedPlan {
	if len(shared) == 0 {
		return SharedPlan{Rest: rows}
	}
	index := indexShared(shared, own)
	answered := make(map[answerKey]bool, len(answers))
	for _, a := range answers {
		answered[answerKey{strings.ToLower(strings.TrimSpace(a.Username)), a.PersonID}] = a.Same
	}
	claimedBy := map[*entities.SharedPerson]int{}
	var plan SharedPlan
	claim := func(row Row, person *entities.SharedPerson, by string) {
		if first := claimedBy[person]; first != 0 {
			plan.Conflicts = append(plan.Conflicts, Problem{Line: row.Line, Username: row.Username,
				Reason: fmt.Sprintf("%q, shared from %s, is already matched by line %d", person.Username, person.From.Name, first)})
			return
		}
		claimedBy[person] = row.Line
		plan.Matches = append(plan.Matches, matchOf(row, person, by))
	}
	for _, row := range rows {
		person, by, hint, reason := index.match(row)
		switch {
		case reason != "":
			plan.Conflicts = append(plan.Conflicts, Problem{Line: row.Line, Username: row.Username, Reason: reason})
		case person == nil:
			plan.Rest = append(plan.Rest, row)
		case by != "":
			claim(row, person, by)
		default:
			same, ok := answered[answerKey{strings.ToLower(row.Username), person.ID}]
			switch {
			case !ok:
				plan.Questions = append(plan.Questions, SharedQuestion{Row: row, Person: *person, Hint: hint})
			case same:
				claim(row, person, matchedByConfirming)
			case strings.EqualFold(row.Username, person.Username):
				plan.Conflicts = append(plan.Conflicts, Problem{Line: row.Line, Username: row.Username,
					Reason: fmt.Sprintf("said to be somebody else, but %q is the username of %s, shared from %s; tasks name people by username, so change it in the source",
						row.Username, person.DisplayName, person.From.Name)})
			default:
				plan.Rest = append(plan.Rest, row)
			}
		}
	}
	return plan
}

func indexShared(shared []entities.SharedPerson, own []entities.WorkflowUser) sharedIndex {
	index := sharedIndex{
		byLink: map[string]*entities.SharedPerson{}, byOwnEmail: map[string]*entities.SharedPerson{},
		byUsername: map[string]*entities.SharedPerson{}, byEmail: map[string]*entities.SharedPerson{},
		ownExternal: map[string]bool{}, ownUsername: map[string]bool{},
	}
	emails, ownEmails := map[string]int{}, map[string]int{}
	for i := range shared {
		person := &shared[i]
		index.byUsername[strings.ToLower(person.Username)] = person
		if person.ExternalID != "" {
			index.byLink[person.ExternalID] = person
		}
		if email := emailKey(person.Email); email != "" {
			emails[email]++
			index.byEmail[email] = person
		}
		if email := emailKey(person.OrganizationEmail); email != "" {
			ownEmails[email]++
			index.byOwnEmail[email] = person
		}
	}
	for email, n := range emails {
		if n > 1 {
			delete(index.byEmail, email)
		}
	}
	for email, n := range ownEmails {
		if n > 1 {
			delete(index.byOwnEmail, email)
		}
	}
	for _, person := range own {
		index.ownUsername[strings.ToLower(person.Username)] = true
		if person.ExternalID != "" {
			index.ownExternal[person.ExternalID] = true
		}
	}
	return index
}

// match finds the shared person a row names and how, or the one it may name
// and the hint; or says why a row that points at one cannot be applied.
func (x sharedIndex) match(row Row) (person *entities.SharedPerson, by, hint, reason string) {
	username := strings.ToLower(row.Username)
	if row.ExternalID != "" && x.ownExternal[row.ExternalID] {
		if named := x.byUsername[username]; named != nil && !x.ownUsername[username] {
			// One of the organization's own, renamed in the source to the
			// name of somebody shared with it: two people of one name.
			return nil, "", "", fmt.Sprintf("%q is the username of somebody shared from %s", row.Username, named.From.Name)
		}
		return nil, "", "", ""
	}
	if person := x.byLink[row.ExternalID]; row.ExternalID != "" && person != nil {
		return person, matchedByExternalID, "", ""
	}
	if x.ownUsername[username] {
		return nil, "", "", ""
	}
	email := emailKey(row.Email)
	if person := x.byOwnEmail[email]; email != "" && person != nil {
		if row.ExternalID != "" && person.ExternalID != "" && person.ExternalID != row.ExternalID {
			return nil, "", "", fmt.Sprintf("the email is the one your organization has for %q, shared from %s, whom it knows by ID %q",
				person.Username, person.From.Name, person.ExternalID)
		}
		return person, matchedByOwnEmail, "", ""
	}
	byEmail, byUsername := x.byEmail[email], x.byUsername[username]
	if email == "" {
		byEmail = nil
	}
	if byEmail != nil && byUsername != nil && byEmail != byUsername {
		return nil, "", "", fmt.Sprintf("the email is %q's, shared from %s, but the username is %q's, shared from %s",
			byEmail.Username, byEmail.From.Name, byUsername.Username, byUsername.From.Name)
	}
	switch {
	case byEmail != nil && byUsername != nil:
		person, hint = byUsername, hintBoth
	case byUsername != nil:
		person, hint = byUsername, hintUsername
	case byEmail != nil:
		person, hint = byEmail, hintEmail
	default:
		return nil, "", "", ""
	}
	if row.ExternalID != "" && person.ExternalID != "" && person.ExternalID != row.ExternalID {
		if hint == hintEmail {
			// Somebody the organization already knows by another ID, with
			// the same home address: most likely two people, so the row is
			// new rather than a question.
			return nil, "", "", ""
		}
		return nil, "", "", fmt.Sprintf("the username is %q's, shared from %s, whom your organization knows by ID %q",
			person.Username, person.From.Name, person.ExternalID)
	}
	return person, "", hint, ""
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
	if row.Active != person.Active {
		differs = append(differs, "active")
	}
	row.Username = person.Username
	return SharedMatch{Row: row, Person: *person, By: by, Differs: differs}
}

// Detail says, in words, what importing a matched row does.
func (m SharedMatch) Detail() string {
	by := m.By
	if by == matchedByExternalID {
		by = fmt.Sprintf("%s %s", by, m.Row.ExternalID)
	}
	detail := fmt.Sprintf("shared from %s, matched by %s", m.Person.From.Name, by)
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
