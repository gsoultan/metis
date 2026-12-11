package impl

import (
	"context"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/peoplematch"
)

// CheckPeopleMatchesWith gives the deploy the project's person fields, so a
// step offered to "people who match" is checked against the fields the
// project has. Wired by the composition root, which holds the People
// directory; without it a process naming such a rule is refused.
func (s *definitionService) CheckPeopleMatchesWith(personFields func(ctx context.Context, projectID uuid.UUID) ([]entities.PersonField, error)) {
	s.personFields = personFields
}

// checkPeopleMatches refuses a process whose people-match rules name a field
// the project does not keep, a choice it does not offer, or a test the field
// cannot take. A rule found wrong when a task is made would leave the task
// with nobody it may be offered to; found here, it is fixed before any run.
func (s *definitionService) checkPeopleMatches(ctx context.Context, def *entities.ProcessDefinition) error {
	finder := &peopleMatchFinder{}
	def.Accept(finder)
	if len(finder.steps) == 0 {
		return nil
	}
	if s.personFields == nil {
		return apierr.Invalidf("the step %q is offered to people who match, and this server keeps no People to match", stepLabel(finder.steps[0]))
	}
	var projectID uuid.UUID
	if def.Project != nil {
		projectID = def.Project.ID
	}
	fields, err := s.personFields(ctx, projectID)
	if err != nil {
		return err
	}
	for _, step := range finder.steps {
		rule, _, err := entities.PeopleMatchOf(*step)
		if err == nil {
			err = peoplematch.Validate(rule, fields)
		}
		if err != nil {
			return apierr.Invalidf("the step %q: %v", stepLabel(step), err)
		}
	}
	return nil
}

// peopleMatchFinder collects the steps that name a people-match rule.
type peopleMatchFinder struct {
	steps []*entities.Node
}

func (f *peopleMatchFinder) VisitDefinition(*entities.ProcessDefinition) {}

func (f *peopleMatchFinder) VisitFlowNode(n *entities.Node) {
	if _, named := n.Properties[entities.PeopleMatchProperty]; named {
		f.steps = append(f.steps, n)
	}
}

func (f *peopleMatchFinder) VisitSequenceFlow(*entities.SequenceFlow) {}
