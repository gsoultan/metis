package pg

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/organization"
	"github.com/gsoultan/metis/server/repositories/store/personshare"
	"github.com/gsoultan/metis/server/repositories/store/unitshare"
)

// unitSharesFrom reads the units and organizations of unit share rows, and
// who in each unit the share reaches. A share of a unit since deleted is
// left out: there is no unit left to share.
func unitSharesFrom(ctx context.Context, ex runtime.Executor, rows []unitshare.Row) ([]entities.UnitShare, error) {
	if len(rows) == 0 {
		return []entities.UnitShare{}, nil
	}
	units, err := unitNames(ctx, ex, rows)
	if err != nil {
		return nil, err
	}
	orgs, err := unitShareOrganizations(ctx, ex, rows)
	if err != nil {
		return nil, err
	}
	reach, err := reachOf(ctx, ex, rows, orgs)
	if err != nil {
		return nil, err
	}
	out := make([]entities.UnitShare, 0, len(rows))
	for _, row := range rows {
		name, live := units[row.WorkflowGroupID]
		if !live {
			continue
		}
		share := entities.UnitShare{
			ID:         row.ID,
			Unit:       entities.UnitRef{ID: row.WorkflowGroupID, Name: name},
			From:       entities.OrganizationRef{ID: row.FromOrganizationID, Name: orgs[row.FromOrganizationID]},
			To:         entities.OrganizationRef{ID: row.ToOrganizationID, Name: orgs[row.ToOrganizationID]},
			SharedBy:   row.SharedBy,
			SharedAt:   row.CreatedAt,
			AcceptedBy: valueOr(row.AcceptedBy),
			People:     reach[row.ID].people,
			NotShared:  reach[row.ID].gaps,
		}
		if at, ok := row.AcceptedAt.Get(); ok {
			share.AcceptedAt = &at
		}
		out = append(out, share)
	}
	return out, nil
}

func unitShareOrganizations(ctx context.Context, ex runtime.Executor, rows []unitshare.Row) (map[[16]byte]string, error) {
	ids := make([][16]byte, 0, 2*len(rows))
	for _, row := range rows {
		ids = append(ids, row.FromOrganizationID, row.ToOrganizationID)
	}
	orgs, err := everyRow[organization.Row](ctx, ex, organization.New().Where(organization.ID.In(ids...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the organizations of the unit shares: %w", err)
	}
	out := make(map[[16]byte]string, len(orgs))
	for _, o := range orgs {
		out[o.ID] = o.Name
	}
	return out, nil
}

// unitReach is how many of the home organization's people are in a shared
// unit, and who of them the share does not reach.
type unitReach struct {
	people int
	gaps   []entities.UnitShareGap
}

// reachOf works out each share's reach, one home organization at a time.
func reachOf(ctx context.Context, ex runtime.Executor, rows []unitshare.Row, orgs map[[16]byte]string) (map[[16]byte]unitReach, error) {
	byHome := map[[16]byte][]unitshare.Row{}
	for _, row := range rows {
		byHome[row.FromOrganizationID] = append(byHome[row.FromOrganizationID], row)
	}
	out := make(map[[16]byte]unitReach, len(rows))
	names := takenNames{}
	for from, shares := range byHome {
		cover, err := unitMembersOf(ctx, ex, from, shares, nil)
		if err != nil {
			return nil, err
		}
		shared, err := acceptedPairs(ctx, ex, from)
		if err != nil {
			return nil, err
		}
		for _, share := range shares {
			reach, err := reachOfShare(ctx, ex, share, cover, shared, names, orgs[share.ToOrganizationID])
			if err != nil {
				return nil, err
			}
			out[share.ID] = reach
		}
	}
	return out, nil
}

// reachOfShare names who in the unit is not shared through it: somebody
// the other organization already has a person of the same username for.
func reachOfShare(ctx context.Context, ex runtime.Executor, share unitshare.Row, cover unitCover, shared map[sharePair]bool, names takenNames, toName string) (unitReach, error) {
	members := cover.members[share.ID]
	reach := unitReach{people: len(members)}
	for _, id := range members {
		if shared[sharePair{person: id, to: share.ToOrganizationID}] {
			continue
		}
		person := cover.people[id]
		free, err := names.free(ctx, ex, share.ToOrganizationID, person)
		if err != nil {
			return reach, err
		}
		if free {
			continue
		}
		reach.gaps = append(reach.gaps, entities.UnitShareGap{
			Person: personRefOf(person),
			Reason: fmt.Sprintf("%s already has somebody called %q; rename or merge them there", toName, person.Username),
		})
	}
	return reach, nil
}

// acceptedPairs is every accepted share of the organization's people, by
// person and the organization they are shared with.
func acceptedPairs(ctx context.Context, ex runtime.Executor, from [16]byte) (map[sharePair]bool, error) {
	rows, err := readShares(ctx, ex, personshare.New().
		Where(personshare.FromOrganizationID.Eq(from), personshare.AcceptedAt.IsNotNull()))
	if err != nil {
		return nil, err
	}
	out := make(map[sharePair]bool, len(rows))
	for _, row := range rows {
		out[sharePair{person: row.WorkflowUserID, to: row.ToOrganizationID}] = true
	}
	return out, nil
}

// countEnding counts what ending a unit share takes: the people shared
// through it that no other unit share of their home covers, and what the
// receiving organization kept about them.
func countEnding(ctx context.Context, ex runtime.Executor, share unitshare.Row, out *entities.UnitShareEnding) error {
	through, err := readShares(ctx, ex, personshare.New().Where(personshare.UnitShareID.Eq(share.ID)))
	if err != nil || len(through) == 0 {
		return err
	}
	people := make([][16]byte, 0, len(through))
	for _, row := range through {
		people = append(people, row.WorkflowUserID)
	}
	others, err := unitShareSync{from: share.FromOrganizationID, without: [][16]byte{share.ID}}.acceptedShares(ctx, ex)
	if err != nil {
		return err
	}
	cover, err := unitMembersOf(ctx, ex, share.FromOrganizationID, others, people)
	if err != nil {
		return err
	}
	stays := cover.wanted(others)
	for _, row := range through {
		if _, ok := stays[sharePair{person: row.WorkflowUserID, to: row.ToOrganizationID}]; ok {
			continue
		}
		taken, err := takeShareAway(ctx, ex, row, false)
		if err != nil {
			return err
		}
		out.People++
		out.Groups += taken.groups
		out.Projects += taken.projects
	}
	return nil
}
