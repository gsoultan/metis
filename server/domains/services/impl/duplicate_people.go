package impl

import (
	"context"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/peoplemerge"
)

func (s *workflowUserService) FindDuplicatePeople(ctx context.Context, organizationID uuid.UUID) ([]entities.DuplicatePeople, error) {
	if s.groups == nil {
		return nil, errNoOrganizationGroups
	}
	if organizationID == uuid.Nil {
		return nil, apierr.Invalidf("an organization is required")
	}
	people, err := s.groups.EveryPerson(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	records := make([]peoplemerge.Record, 0, len(people))
	for _, p := range people {
		record := peoplemerge.Record{
			ID: p.ID, Username: p.Username, Email: p.Email, ExternalID: p.ExternalID,
			DisplayName: p.DisplayName, Fields: p.Fields,
		}
		if p.Project != nil {
			record.ProjectID = p.Project.ID
		}
		records = append(records, record)
	}
	groups := peoplemerge.Find(records)
	out := make([]entities.DuplicatePeople, 0, len(groups))
	for _, g := range groups {
		set := entities.DuplicatePeople{Reason: g.Reason, Conflicts: g.Conflicts, People: make([]entities.DuplicatePerson, 0, len(g.Records))}
		if set.Conflicts == nil {
			set.Conflicts = []string{}
		}
		for _, r := range g.Records {
			set.People = append(set.People, entities.DuplicatePerson{
				PersonRef: entities.PersonRef{ID: r.ID, Username: r.Username, DisplayName: r.DisplayName},
				Email:     r.Email, ExternalID: r.ExternalID, ProjectID: r.ProjectID,
			})
		}
		out = append(out, set)
	}
	return out, nil
}
