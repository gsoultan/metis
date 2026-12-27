package impl

import (
	"context"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/server/domains/entities"
)

// currentNamer says what renamed people and units are called now.
type currentNamer interface {
	CurrentNames(ctx context.Context, projectID uuid.UUID, kind string, names []string) (map[string]string, error)
}

// WithTaskFormerNames offers a task naming somebody, or a unit, by a name
// they had before a rename to them as they are called now.
func WithTaskFormerNames(namer currentNamer) TaskServiceOption {
	return func(s *taskService) { s.namer = namer }
}

// withCurrentNames is the step's node with its assignee, candidate users and
// candidate units called what they are called now.
//
// A process is written against names and is not edited when somebody is
// renamed. Without this, the task would be offered to a name nobody has, and
// sit in nobody's inbox. The node is copied: it is the definition's.
func (s *taskService) withCurrentNames(ctx context.Context, instance entities.ProcessInstance, node entities.Node) (entities.Node, error) {
	if s.namer == nil || instance.Project == nil {
		return node, nil
	}
	projectID := instance.Project.ID
	people := make([]string, 0, len(node.CandidateUsers)+1)
	if node.Assignee != "" {
		people = append(people, node.Assignee)
	}
	for _, u := range node.CandidateUsers {
		if u != nil && u.Username != "" {
			people = append(people, u.Username)
		}
	}
	units := make([]string, 0, len(node.CandidateGroups))
	for _, g := range node.CandidateGroups {
		if g != nil && g.Name != "" {
			units = append(units, g.Name)
		}
	}
	usernames, err := s.namer.CurrentNames(ctx, projectID, entities.FormerNamePerson, people)
	if err != nil {
		return node, err
	}
	unitNames, err := s.namer.CurrentNames(ctx, projectID, entities.FormerNameGroup, units)
	if err != nil {
		return node, err
	}
	if len(usernames) == 0 && len(unitNames) == 0 {
		return node, nil
	}
	logFormerNames(instance, node, usernames, unitNames)
	node.Assignee = renamedOr(usernames, node.Assignee)
	if node.CandidateUsers != nil {
		users := make([]*entities.User, len(node.CandidateUsers))
		for i, u := range node.CandidateUsers {
			if u != nil {
				renamed := *u
				renamed.Username = renamedOr(usernames, u.Username)
				u = &renamed
			}
			users[i] = u
		}
		node.CandidateUsers = users
	}
	if node.CandidateGroups != nil {
		groups := make([]*entities.Group, len(node.CandidateGroups))
		for i, g := range node.CandidateGroups {
			if g != nil {
				renamed := *g
				renamed.Name = renamedOr(unitNames, g.Name)
				g = &renamed
			}
			groups[i] = g
		}
		node.CandidateGroups = groups
	}
	return node, nil
}

// logFormerNames says a step still names somebody by a former name, so the
// process's owner can be told to update it.
func logFormerNames(instance entities.ProcessInstance, node entities.Node, people, units map[string]string) {
	event := log.Info().Str("instance", instance.ID.String()).Str("node", node.ID)
	for from, to := range people {
		event = event.Str("person:"+from, to)
	}
	for from, to := range units {
		event = event.Str("unit:"+from, to)
	}
	event.Msg("A step names people or units by their former names; the task goes to them as they are called now")
}
