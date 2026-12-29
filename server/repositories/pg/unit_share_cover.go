package pg

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/gsoultan/storm/v2/runtime"

	"github.com/gsoultan/metis/server/repositories/store/unitshare"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
)

// unitCover is who is in an organization's shared units: by unit share,
// the home people in its unit and the units inside it.
type unitCover struct {
	members map[[16]byte][][16]byte
	people  map[[16]byte]workflowuser.Row
}

// wanted is every person share the unit shares call for, through the
// oldest unit share that covers the person.
func (c unitCover) wanted(shares []unitshare.Row) map[sharePair]unitshare.Row {
	out := map[sharePair]unitshare.Row{}
	for _, share := range shares {
		for _, person := range c.members[share.ID] {
			pair := sharePair{person: person, to: share.ToOrganizationID}
			if _, taken := out[pair]; !taken {
				out[pair] = share
			}
		}
	}
	return out
}

// unitMembersOf reads who each unit share covers: the organization's own
// people placed in the unit or a unit inside it. Somebody another
// organization shares with this one is not this one's to pass on. people,
// when not nil, narrows it to them.
func unitMembersOf(ctx context.Context, ex runtime.Executor, from [16]byte, shares []unitshare.Row, people [][16]byte) (unitCover, error) {
	out := unitCover{members: map[[16]byte][][16]byte{}, people: map[[16]byte]workflowuser.Row{}}
	if len(shares) == 0 {
		return out, nil
	}
	groups, err := organizationGroups(ctx, ex, uuid.UUID(from))
	if err != nil {
		return out, err
	}
	tree := treeOf(groups)
	units := map[[16]byte][][16]byte{}
	var shared [][16]byte
	for _, share := range shares {
		for unit := range tree.Within(share.WorkflowGroupID) {
			units[share.ID] = append(units[share.ID], unit)
			shared = append(shared, unit)
		}
	}
	slices.SortFunc(shared, compareKeys)
	inUnit, err := placesIn(ctx, ex, slices.Compact(shared), people)
	if err != nil {
		return out, err
	}
	home, err := homePeople(ctx, ex, from, inUnit)
	if err != nil {
		return out, err
	}
	out.people = home
	for _, share := range shares {
		out.members[share.ID] = membersOfUnits(units[share.ID], inUnit, home)
	}
	return out, nil
}

// membersOfUnits is the home people in any of the units, each once.
func membersOfUnits(units [][16]byte, inUnit map[[16]byte][][16]byte, home map[[16]byte]workflowuser.Row) [][16]byte {
	var out [][16]byte
	for _, unit := range units {
		for _, person := range inUnit[unit] {
			if _, ok := home[person]; ok {
				out = append(out, person)
			}
		}
	}
	slices.SortFunc(out, compareKeys)
	return slices.Compact(out)
}

// placesIn reads who is placed in each of the units, narrowed to people
// when it is not nil. A position outside its dates still counts: the share
// follows the unit's members, not today's rota.
func placesIn(ctx context.Context, ex runtime.Executor, units [][16]byte, people [][16]byte) (map[[16]byte][][16]byte, error) {
	out := map[[16]byte][][16]byte{}
	if len(units) == 0 {
		return out, nil
	}
	read := func(q workflowgroupmembership.Query) error {
		rows, err := everyRow[workflowgroupmembership.Row](ctx, ex, q)
		if err != nil {
			return fmt.Errorf("could not read who is in the shared units: %w", err)
		}
		for _, m := range rows {
			out[m.WorkflowGroupID] = append(out[m.WorkflowGroupID], m.WorkflowUserID)
		}
		return nil
	}
	for unitChunk := range slices.Chunk(units, groupNamesChunk) {
		q := workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowGroupID.In(unitChunk...))
		if people == nil {
			if err := read(q); err != nil {
				return nil, err
			}
			continue
		}
		for chunk := range slices.Chunk(people, groupNamesChunk) {
			if err := read(q.Where(workflowgroupmembership.WorkflowUserID.In(chunk...))); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// homePeople reads, of everybody placed in the units, those whose home is
// the organization.
func homePeople(ctx context.Context, ex runtime.Executor, from [16]byte, inUnit map[[16]byte][][16]byte) (map[[16]byte]workflowuser.Row, error) {
	var ids [][16]byte
	for _, people := range inUnit {
		ids = append(ids, people...)
	}
	slices.SortFunc(ids, compareKeys)
	ids = slices.Compact(ids)
	out := make(map[[16]byte]workflowuser.Row, len(ids))
	for chunk := range slices.Chunk(ids, groupNamesChunk) {
		rows, err := everyRow[workflowuser.Row](ctx, ex, workflowuser.New().
			Where(workflowuser.ID.In(chunk...), workflowuser.OrganizationID.Eq(from)))
		if err != nil {
			return nil, fmt.Errorf("could not read the people of the shared units: %w", err)
		}
		for _, row := range rows {
			out[row.ID] = row
		}
	}
	return out, nil
}
