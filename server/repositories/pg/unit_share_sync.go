package pg

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/gsoultan/storm/v2/runtime"

	"github.com/gsoultan/metis/server/repositories/store/personshare"
	"github.com/gsoultan/metis/server/repositories/store/unitshare"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
)

// sharePair is one person shared with one organization: what a person
// share is unique over.
type sharePair struct {
	person [16]byte
	to     [16]byte
}

// unitShareSync brings the people shared through an organization's accepted
// unit shares in line with who is in those units now: somebody who joined is
// shared, somebody who left stops being shared, and what the other
// organization kept about them goes with it.
//
// It runs inside the transaction that changed the units, so a share never
// outlives the place in the unit that made it. people narrows it to the
// people a change touched; nil means everybody in the organization's shared
// units, for a change to the units themselves. without names unit shares to
// treat as gone, for the share being ended.
type unitShareSync struct {
	from    [16]byte
	people  [][16]byte
	without [][16]byte
}

// syncUnitSharesOf runs the sync for the people a change to an
// organization's units touched.
func syncUnitSharesOf(ctx context.Context, ex runtime.Executor, from [16]byte, people ...[16]byte) error {
	if len(people) == 0 {
		return nil
	}
	return unitShareSync{from: from, people: people}.run(ctx, ex)
}

// syncEveryUnitShare runs the sync for everybody in the organization's
// shared units.
func syncEveryUnitShare(ctx context.Context, ex runtime.Executor, from [16]byte, without ...[16]byte) error {
	return unitShareSync{from: from, without: without}.run(ctx, ex)
}

func (s unitShareSync) run(ctx context.Context, ex runtime.Executor) error {
	shares, err := s.acceptedShares(ctx, ex)
	if err != nil {
		return err
	}
	through, err := s.sharesThroughUnits(ctx, ex)
	if err != nil {
		return err
	}
	// The organizations that share no unit, nearly all of them, stop here.
	if len(shares) == 0 && len(through) == 0 {
		return nil
	}
	covered, err := unitMembersOf(ctx, ex, s.from, shares, s.people)
	if err != nil {
		return err
	}
	wanted := covered.wanted(shares)
	if err := s.share(ctx, ex, wanted, covered.people); err != nil {
		return err
	}
	return s.unshare(ctx, ex, wanted, through)
}

// acceptedShares reads the organization's accepted unit shares, oldest
// first, so a person in two shared units is shared through the older.
func (s unitShareSync) acceptedShares(ctx context.Context, ex runtime.Executor) ([]unitshare.Row, error) {
	rows, err := everyRow[unitshare.Row](ctx, ex, unitshare.New().
		Where(unitshare.FromOrganizationID.Eq(s.from), unitshare.AcceptedAt.IsNotNull()))
	if err != nil {
		return nil, fmt.Errorf("could not read the organization's unit shares: %w", err)
	}
	rows = slices.DeleteFunc(rows, func(r unitshare.Row) bool { return slices.Contains(s.without, r.ID) })
	slices.SortFunc(rows, func(a, b unitshare.Row) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return rows, nil
}

// sharesThroughUnits reads the person shares the organization made through
// a unit, for the people the sync is about.
func (s unitShareSync) sharesThroughUnits(ctx context.Context, ex runtime.Executor) ([]personshare.Row, error) {
	q := personshare.New().Where(personshare.FromOrganizationID.Eq(s.from), personshare.UnitShareID.IsNotNull())
	if s.people == nil {
		return readShares(ctx, ex, q)
	}
	var out []personshare.Row
	for chunk := range slices.Chunk(s.people, groupNamesChunk) {
		rows, err := readShares(ctx, ex, q.Where(personshare.WorkflowUserID.In(chunk...)))
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

func readShares(ctx context.Context, ex runtime.Executor, q personshare.Query) ([]personshare.Row, error) {
	rows, err := everyRow[personshare.Row](ctx, ex, q)
	if err != nil {
		return nil, fmt.Errorf("could not read the people shared through units: %w", err)
	}
	return rows, nil
}

// share makes or keeps a person share for everybody a unit share covers.
func (s unitShareSync) share(ctx context.Context, ex runtime.Executor, wanted map[sharePair]unitshare.Row, people map[[16]byte]workflowuser.Row) error {
	existing, err := s.existingShares(ctx, ex, wanted)
	if err != nil {
		return err
	}
	names := takenNames{}
	for _, pair := range sortedPairs(wanted) {
		through := wanted[pair]
		row, found := existing[pair]
		if found {
			if err := keepShare(ctx, ex, row, through, people[pair.person], names); err != nil {
				return err
			}
			continue
		}
		free, err := names.free(ctx, ex, pair.to, people[pair.person])
		if err != nil {
			return err
		}
		if !free {
			continue
		}
		if err := insertUnitPersonShare(ctx, ex, pair, through); err != nil {
			return err
		}
		names.take(pair.to, people[pair.person].Username)
	}
	return nil
}

// existingShares reads the person shares already made for the pairs.
func (s unitShareSync) existingShares(ctx context.Context, ex runtime.Executor, wanted map[sharePair]unitshare.Row) (map[sharePair]personshare.Row, error) {
	out := make(map[sharePair]personshare.Row, len(wanted))
	people := make([][16]byte, 0, len(wanted))
	for pair := range wanted {
		people = append(people, pair.person)
	}
	slices.SortFunc(people, compareKeys)
	people = slices.Compact(people)
	for chunk := range slices.Chunk(people, groupNamesChunk) {
		rows, err := readShares(ctx, ex, personshare.New().
			Where(personshare.FromOrganizationID.Eq(s.from), personshare.WorkflowUserID.In(chunk...)))
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[sharePair{person: row.WorkflowUserID, to: row.ToOrganizationID}] = row
		}
	}
	return out, nil
}

// keepShare brings a share that is already there in line: a share made
// through a unit since ended moves to the one that covers the person now,
// and a share of the person alone still waiting is accepted, the other
// organization having accepted the unit they are in. It stays a share of
// the person alone, so leaving the unit does not end it.
func keepShare(ctx context.Context, ex runtime.Executor, row personshare.Row, through unitshare.Row, person workflowuser.Row, names takenNames) error {
	var m personshare.Mut
	switch {
	case row.UnitShareID.Valid && row.UnitShareID.V != through.ID:
		m.SetUnitShareID(through.ID)
	case !row.UnitShareID.Valid && !row.AcceptedAt.Valid:
		free, err := names.free(ctx, ex, row.ToOrganizationID, person)
		if err != nil || !free {
			return err
		}
		m.SetAcceptedBy(through.AcceptedBy.V)
		m.SetAcceptedAtNow()
		names.take(row.ToOrganizationID, person.Username)
	default:
		return nil
	}
	m.SetUpdatedAtNow()
	if _, err := personshare.New().Where(personshare.ID.Eq(row.ID)).UpdateAll(ctx, ex, m); err != nil {
		return fmt.Errorf("could not keep %s shared: %w", person.Username, err)
	}
	return nil
}

// insertUnitPersonShare shares a person through a unit share, accepted as
// the unit share was.
func insertUnitPersonShare(ctx context.Context, ex runtime.Executor, pair sharePair, through unitshare.Row) error {
	ins := personshare.Create()
	ins.SetWorkflowUserID(pair.person)
	ins.SetFromOrganizationID(through.FromOrganizationID)
	ins.SetToOrganizationID(pair.to)
	ins.SetSharedBy(through.SharedBy)
	ins.SetAcceptedBy(through.AcceptedBy.V)
	ins.SetAcceptedAt(time.Now())
	ins.SetUnitShareID(through.ID)
	if _, err := ins.Insert(ctx, ex); err != nil {
		return fmt.Errorf("could not share a person of a shared unit: %w", err)
	}
	return nil
}

// unshare ends the shares made through a unit for people no unit share
// covers any more.
func (s unitShareSync) unshare(ctx context.Context, ex runtime.Executor, wanted map[sharePair]unitshare.Row, through []personshare.Row) error {
	for _, row := range through {
		if _, still := wanted[sharePair{person: row.WorkflowUserID, to: row.ToOrganizationID}]; still {
			continue
		}
		if _, err := takeShareAway(ctx, ex, row, true); err != nil {
			return err
		}
	}
	return nil
}

func sortedPairs(wanted map[sharePair]unitshare.Row) []sharePair {
	pairs := make([]sharePair, 0, len(wanted))
	for pair := range wanted {
		pairs = append(pairs, pair)
	}
	slices.SortFunc(pairs, func(a, b sharePair) int {
		if c := compareKeys(a.to, b.to); c != 0 {
			return c
		}
		return compareKeys(a.person, b.person)
	})
	return pairs
}
