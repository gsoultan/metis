package impl

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/adapters"
	"github.com/gsoultan/metis/server/domains/entities"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

// MaxPeopleCleanUp bounds how many people one clean-up takes: each removal is
// its own transaction, and a caller with more sends them in batches.
const MaxPeopleCleanUp = 500

// personUses collects, per username, what in a project still needs them.
type personUses struct {
	byName map[string][]entities.PersonUse
	// index finds the use of one kind and name already noted for a person,
	// so a model naming somebody on three steps is one use, not three.
	index map[string]int
}

func newPersonUses() *personUses {
	return &personUses{byName: map[string][]entities.PersonUse{}, index: map[string]int{}}
}

// add notes a use, or adds count to the same use noted before.
func (u *personUses) add(username, kind, name string, count int) {
	username = strings.TrimSpace(username)
	if username == "" || isAssignmentExpression(username) {
		return
	}
	key := username + "\x00" + kind + "\x00" + name
	if i, ok := u.index[key]; ok {
		u.byName[username][i].Count += count
		return
	}
	u.index[key] = len(u.byName[username])
	u.byName[username] = append(u.byName[username], entities.PersonUse{Kind: kind, Name: name, Count: count})
}

// PeopleUsage lists the project's people, each with what still needs them.
//
// What counts is what would be left naming somebody who is no longer there:
// an open task they hold, are offered or delegated; a live process model or
// decision table that names them; another person whose person field, such as
// who they report to, names them; and a run they started that has not
// finished, which may give work back to its starter. What they did in the
// past does not count: removal keeps the record and its history.
func (s *peopleSwitchOverService) PeopleUsage(ctx context.Context, projectID uuid.UUID) ([]entities.PersonUsage, error) {
	if projectID == uuid.Nil {
		return nil, apierr.Invalidf("a project is required")
	}
	// The directory first: it asks the tenant scope about the project, so a
	// project outside the caller's organization goes no further.
	people, err := s.participants.ListByProject(ctx, projectID, 0)
	if err != nil {
		return nil, err
	}
	uses, err := s.usesIn(ctx, projectID, people)
	if err != nil {
		return nil, err
	}
	out := make([]entities.PersonUsage, 0, len(people))
	for _, p := range people {
		found := uses.byName[p.Username]
		if found == nil {
			found = []entities.PersonUse{}
		}
		out = append(out, entities.PersonUsage{ID: p.ID, Username: p.Username, DisplayName: p.DisplayName, Active: p.Active, Uses: found})
	}
	return out, nil
}

func (s *peopleSwitchOverService) usesIn(ctx context.Context, projectID uuid.UUID, people []entities.WorkflowUser) (*personUses, error) {
	uses := newPersonUses()
	if err := s.openTaskUses(ctx, projectID, uses); err != nil {
		return nil, err
	}
	if err := s.modelUses(ctx, projectID, uses); err != nil {
		return nil, err
	}
	if err := s.decisionUses(ctx, projectID, people, uses); err != nil {
		return nil, err
	}
	if err := s.personFieldUses(ctx, projectID, people, uses); err != nil {
		return nil, err
	}
	runs, err := s.repo.Process().UnfinishedByStarter(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for who, n := range runs {
		uses.add(who, entities.PersonUseRun, "", int(n))
	}
	return uses, nil
}

func (s *peopleSwitchOverService) openTaskUses(ctx context.Context, projectID uuid.UUID, uses *personUses) error {
	rows, err := s.repo.Task().ListOpenByProject(ctx, projectID)
	if err != nil {
		return fmt.Errorf("read the project's open tasks: %w", err)
	}
	for _, m := range rows {
		t := adapters.TaskEntityAdapter{Model: m}.ToEntity()
		named := map[string]bool{}
		if t.Assignee != nil {
			named[t.Assignee.Username] = true
		}
		named[t.OwnerUsername()] = true
		for _, u := range t.CandidateUsers {
			if u != nil {
				named[u.Username] = true
			}
		}
		for who := range named {
			uses.add(who, entities.PersonUseOpenTask, "", 1)
		}
	}
	return nil
}

func (s *peopleSwitchOverService) modelUses(ctx context.Context, projectID uuid.UUID, uses *personUses) error {
	keys, err := s.repo.Definition().ListKeysByProject(ctx, projectID)
	if err != nil {
		return fmt.Errorf("read the project's models: %w", err)
	}
	for _, key := range keys {
		m, err := s.repo.Definition().GetLiveByProjectKey(ctx, projectID, key)
		if err != nil {
			if errors.Is(err, apierr.ErrNotFound) {
				// Every version withdrawn: it gives nobody work.
				continue
			}
			return fmt.Errorf("read the live version of %s: %w", key, err)
		}
		def := adapters.DefinitionEntityAdapter{Model: m}.ToEntity()
		for _, node := range def.Nodes {
			if node == nil {
				continue
			}
			uses.add(node.Assignee, entities.PersonUseModel, key, 0)
			for _, u := range node.CandidateUsers {
				if u != nil {
					uses.add(u.Username, entities.PersonUseModel, key, 0)
				}
			}
			// A people rule can name somebody outright, as "reports to hana".
			// A rule that cannot be read names nobody here; the step refuses
			// to run for the same reason.
			match, ok, err := entities.PeopleMatchOf(*node)
			if err != nil || !ok {
				continue
			}
			conditions := slices.Clone(match.Where)
			for _, r := range match.Rules {
				conditions = append(conditions, r.Where...)
			}
			for _, c := range conditions {
				uses.add(c.Value, entities.PersonUseModel, key, 0)
				for _, v := range c.Values {
					uses.add(v, entities.PersonUseModel, key, 0)
				}
			}
		}
	}
	return nil
}

// decisionUses notes the live decision tables whose rules name a person: an
// approver chosen by a table is a username in one of its cells.
func (s *peopleSwitchOverService) decisionUses(ctx context.Context, projectID uuid.UUID, people []entities.WorkflowUser, uses *personUses) error {
	if len(people) == 0 {
		return nil
	}
	known := make(map[string]bool, len(people))
	for _, p := range people {
		known[p.Username] = true
	}
	for page := 1; ; page++ {
		keys, err := s.repo.Decision().ListKeysByProject(ctx, projectID, "", repocontracts.Pagination{Page: page, PageSize: repocontracts.MaxPageSize})
		if err != nil {
			return fmt.Errorf("read the project's decisions: %w", err)
		}
		for _, k := range keys.Items {
			if k.LiveVersion == 0 {
				continue
			}
			table, err := s.repo.Decision().GetLiveByKey(ctx, projectID, k.Key)
			if err != nil {
				if errors.Is(err, apierr.ErrNotFound) {
					continue
				}
				return fmt.Errorf("read the live version of %s: %w", k.Key, err)
			}
			for _, r := range table.Rules {
				cells := make([]any, 0, len(r.Inputs)+len(r.Outputs))
				for _, in := range r.Inputs {
					cells = append(cells, in)
				}
				cells = append(cells, r.Outputs...)
				for _, cell := range cells {
					for _, who := range namesInCell(cell, known) {
						uses.add(who, entities.PersonUseDecision, k.Key, 0)
					}
				}
			}
		}
		if len(keys.Items) == 0 || int64(page*keys.PageSize) >= keys.Total || keys.PageSize == 0 {
			return nil
		}
	}
}

// namesInCell returns the known usernames a decision cell holds: the whole
// cell, quoted or not, or any quoted string inside it, as in a list. Only
// whole values count, so "ann" in "anne" is not a use of ann.
func namesInCell(cell any, known map[string]bool) []string {
	text, ok := cell.(string)
	if !ok {
		return nil
	}
	text = strings.TrimSpace(text)
	var found []string
	if unquoted := strings.Trim(text, `"`); known[unquoted] {
		found = append(found, unquoted)
	}
	parts := strings.Split(text, `"`)
	// Every odd part sits between a pair of quotes.
	for i := 1; i < len(parts); i += 2 {
		if known[parts[i]] && !slices.Contains(found, parts[i]) {
			found = append(found, parts[i])
		}
	}
	return found
}

// personFieldUses notes the people whose person field names somebody: the
// one named is needed by them, as a manager is by the people who report to
// them. Without the fields' kinds every value is read, which can only keep
// more people, never fewer.
func (s *peopleSwitchOverService) personFieldUses(ctx context.Context, projectID uuid.UUID, people []entities.WorkflowUser, uses *personUses) error {
	var personKeys map[string]bool
	if s.fields != nil {
		fields, err := s.fields.ListByProject(ctx, projectID)
		if err != nil {
			return fmt.Errorf("read the project's person fields: %w", err)
		}
		personKeys = map[string]bool{}
		for _, f := range fields {
			if f.Kind == entities.PersonFieldPerson {
				personKeys[f.Key] = true
			}
		}
	}
	known := make(map[string]bool, len(people))
	ids := make([]uuid.UUID, 0, len(people))
	byID := make(map[uuid.UUID]string, len(people))
	for _, p := range people {
		known[p.Username] = true
		ids = append(ids, p.ID)
		byID[p.ID] = p.Username
	}
	// A manager through a position, as the organization's units say.
	reporters, err := s.participants.ReportersOf(ctx, ids)
	if err != nil {
		return err
	}
	for manager, names := range reporters {
		for _, name := range names {
			if name != byID[manager] {
				uses.add(byID[manager], entities.PersonUsePerson, name, 0)
			}
		}
	}
	for _, p := range people {
		for key, value := range p.Fields {
			if personKeys != nil && !personKeys[key] {
				continue
			}
			value = strings.TrimSpace(value)
			if value == "" || value == p.Username || !known[value] {
				continue
			}
			uses.add(value, entities.PersonUsePerson, p.Username, 0)
		}
	}
	return nil
}

// CleanUpPeople takes out of the project's People the ones asked for that
// nothing still needs.
//
// What needs them is read again here rather than trusted from the list the
// caller was shown: a task may have reached somebody since. Anybody needed
// now is kept and said why, and so is anybody the removal refuses, such as a
// person the project reaches through its people scope rather than its list.
// Removal is the project's usual one: the record and its history are kept,
// and an import that names them again brings them back.
func (s *peopleSwitchOverService) CleanUpPeople(ctx context.Context, projectID uuid.UUID, ids []uuid.UUID, actor string) (entities.PeopleCleanUp, error) {
	result := entities.PeopleCleanUp{Removed: []string{}}
	if len(ids) == 0 {
		return result, apierr.Invalidf("name at least one person to clean up")
	}
	if len(ids) > MaxPeopleCleanUp {
		return result, apierr.Invalidf("at most %d people can be cleaned up at once; send the rest in another request", MaxPeopleCleanUp)
	}
	usage, err := s.PeopleUsage(ctx, projectID)
	if err != nil {
		return result, err
	}
	byID := make(map[uuid.UUID]entities.PersonUsage, len(usage))
	for _, u := range usage {
		byID[u.ID] = u
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		person, ok := byID[id]
		switch {
		case !ok:
			result.Kept = append(result.Kept, entities.KeptPerson{ID: id, Why: "not one of this project's people"})
			continue
		case len(person.Uses) > 0:
			result.Kept = append(result.Kept, entities.KeptPerson{ID: id, Username: person.Username, Why: "still needed", Uses: person.Uses})
			continue
		}
		if err := s.participants.RemoveFromProject(ctx, projectID, id); err != nil {
			if !errors.Is(err, apierr.ErrInvalidArgument) && !errors.Is(err, apierr.ErrNotFound) && !errors.Is(err, apierr.ErrConflict) {
				return result, err
			}
			result.Kept = append(result.Kept, entities.KeptPerson{ID: id, Username: person.Username, Why: err.Error()})
			continue
		}
		result.Removed = append(result.Removed, person.Username)
	}
	if len(result.Removed) > 0 {
		log.Info().
			Str("project_id", projectID.String()).
			Strs("removed", result.Removed).
			Str("changed_by", actor).
			Msg("People nothing needed were cleaned up")
	}
	return result, nil
}
