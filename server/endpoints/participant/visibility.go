package participant

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/userimport"
	"github.com/gsoultan/metis/server/domains/services"
	"github.com/gsoultan/metis/server/endpoints/principal"
)

// hiddenFields is the keys of the project's person fields whose values the
// caller may not read. When the fields cannot be read, every value is
// hidden: who may read a salary band is not guessed.
func hiddenFields(ctx context.Context, s services.ServiceFacade, projectID uuid.UUID) (hidden []string, all bool) {
	fields, err := s.ListPersonFields(ctx, projectID)
	if err != nil {
		return nil, true
	}
	return entities.HiddenFrom(fields, principal.Roles(ctx)), false
}

// redactPeople leaves out of each person the values the caller may not read.
// The people are copied: what the service returned is not changed.
func redactPeople(ctx context.Context, s services.ServiceFacade, projectID uuid.UUID, people []entities.WorkflowUser) []entities.WorkflowUser {
	hidden, all := hiddenFields(ctx, s, projectID)
	if len(hidden) == 0 && !all {
		return people
	}
	out := make([]entities.WorkflowUser, len(people))
	for i, person := range people {
		if all {
			person.Fields = nil
		} else {
			person.Fields = redactValues(person.Fields, hidden)
		}
		out[i] = person
	}
	return out
}

// redactOrganizationPeople leaves out of each of an organization's people
// the field values the caller may not read, by the organization's fields.
// When the fields cannot be read, every value is left out.
func redactOrganizationPeople(ctx context.Context, s services.ServiceFacade, organizationID uuid.UUID, people []entities.OrganizationPerson) []entities.OrganizationPerson {
	fields, err := s.ListOrganizationPersonFields(ctx, organizationID)
	hidden := entities.HiddenFrom(fields, principal.Roles(ctx))
	if err == nil && len(hidden) == 0 {
		return people
	}
	out := make([]entities.OrganizationPerson, len(people))
	for i, person := range people {
		if err != nil {
			person.Fields = nil
		} else {
			person.Fields = redactValues(person.Fields, hidden)
		}
		out[i] = person
	}
	return out
}

func redactValues(values map[string]string, hidden []string) map[string]string {
	if len(values) == 0 || len(hidden) == 0 {
		return values
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	for _, key := range hidden {
		delete(out, key)
	}
	return out
}

// refuseHiddenColumns refuses an import that would write a field the caller
// may not read: whoever may not see a salary band may not overwrite it
// either. A column is written when the mapping names it as field.<key>, or,
// in a CSV, when its header does.
func refuseHiddenColumns(ctx context.Context, s services.ServiceFacade, projectID uuid.UUID, req ImportParticipantsRequest) error {
	hidden, all := hiddenFields(ctx, s, projectID)
	if all {
		return fmt.Errorf("could not read who may read the project's person fields")
	}
	if len(hidden) == 0 {
		return nil
	}
	written := map[string]bool{}
	for metis := range req.Mapping {
		if key, ok := strings.CutPrefix(metis, userimport.FieldPrefix); ok {
			written[key] = true
		}
	}
	if header, _, _ := bytes.Cut(req.CSV, []byte("\n")); len(header) > 0 {
		for _, name := range strings.Split(string(header), ",") {
			name = strings.Trim(strings.TrimSpace(name), `"`)
			if key, ok := strings.CutPrefix(name, userimport.FieldPrefix); ok {
				written[key] = true
			}
		}
	}
	for _, key := range hidden {
		if written[key] {
			return apierr.Forbiddenf("you may not read %s, so an import of yours may not write it; leave the column out, or ask someone who may", key)
		}
	}
	return nil
}
