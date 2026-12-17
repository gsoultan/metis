package impl

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
)

func (s *workflowUserService) MergeOrganizationPeople(ctx context.Context, organizationID uuid.UUID, merge entities.PeopleMerge, dryRun bool) (entities.PeopleMergeResult, error) {
	if s.groups == nil {
		return entities.PeopleMergeResult{}, errNoOrganizationGroups
	}
	if organizationID == uuid.Nil {
		return entities.PeopleMergeResult{}, apierr.Invalidf("an organization is required")
	}
	cleaned, err := cleanPeopleMerge(merge)
	if err != nil {
		return entities.PeopleMergeResult{}, err
	}
	result, err := s.groups.MergePeople(ctx, organizationID, cleaned, !dryRun)
	if err != nil || !result.Applied {
		return result, err
	}
	merged := make([]string, 0, len(result.Merged))
	for _, m := range result.Merged {
		merged = append(merged, m.ID.String())
	}
	log.Info().
		Str("organization_id", organizationID.String()).
		Str("kept", result.Kept.ID.String()).
		Str("merged", strings.Join(merged, ",")).
		Strs("filled", result.Filled).
		Strs("dropped", result.Dropped).
		Str("changed_by", callerName(ctx)).
		Msg("People were merged")
	return result, nil
}

// cleanPeopleMerge refuses a merge that names nobody to merge, the kept
// record among the merged ones, or too many at once, and drops repeats.
func cleanPeopleMerge(merge entities.PeopleMerge) (entities.PeopleMerge, error) {
	if merge.Keep == uuid.Nil {
		return merge, apierr.Invalidf("say which person to keep")
	}
	seen := map[uuid.UUID]bool{}
	ids := make([]uuid.UUID, 0, len(merge.Merge))
	for _, id := range merge.Merge {
		switch {
		case id == uuid.Nil:
			return merge, apierr.Invalidf("a person to merge has no id")
		case id == merge.Keep:
			return merge, apierr.Invalidf("the person to keep cannot also be merged")
		case seen[id]:
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return merge, apierr.Invalidf("say which people to merge into the one kept")
	}
	if len(ids) > entities.MaxPeopleMerged {
		return merge, apierr.Invalidf("at most %d people can be merged at once", entities.MaxPeopleMerged)
	}
	merge.Merge = ids
	return merge, nil
}
