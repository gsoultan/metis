package platformadmins

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

// team is a fixed set of places on the platform team, or one that cannot be
// read.
type team struct {
	roles map[uuid.UUID]string
	err   error
}

func (t team) PlatformRole(_ context.Context, account uuid.UUID) (string, error) {
	return t.roles[account], t.err
}

// The operator's list names accounts by id. Anything else in it names nobody,
// and the nil id in particular must not name every caller without a local
// account, whose id reads as nil.
func TestOnlyAccountIDsNamePlatformAdministrators(t *testing.T) {
	first, second := uuid.New(), uuid.New()
	got := Parse(" " + first.String() + ",,alice, " + uuid.Nil.String() + ",\t" + second.String() + " ")

	if len(got) != 2 {
		t.Fatalf("named %d accounts, want the two ids: %v", len(got), got)
	}
	for _, id := range []uuid.UUID{first, second} {
		if _, ok := got[id]; !ok {
			t.Errorf("%s is not named", id)
		}
	}
}

// The first account listed is the one chosen as owner, so the order is kept,
// and an account listed twice is listed once.
func TestTheOperatorsListKeepsItsOrder(t *testing.T) {
	first, second := uuid.New(), uuid.New()
	got := ParseOrdered(second.String() + "," + first.String() + "," + second.String())
	if want := []uuid.UUID{second, first}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestWhoTheGateAdmits(t *testing.T) {
	named, owner, superAdmin, other := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	errUnreachable := errors.New("database unreachable")
	onTeam := team{roles: map[uuid.UUID]string{owner: "OWNER", superAdmin: "SUPER_ADMIN"}}
	cases := []struct {
		name     string
		team     team
		account  uuid.UUID
		admitted bool
		err      error
	}{
		{"an account the operator names", team{}, named, true, nil},
		{"the owner", onTeam, owner, true, nil},
		{"a super administrator", onTeam, superAdmin, true, nil},
		{"anybody else, an organization's administrators included", onTeam, other, false, nil},
		{"somebody with no account", onTeam, uuid.Nil, false, nil},
		{"a named account while the team cannot be read", team{err: errUnreachable}, named, true, nil},
		{"anybody else while the team cannot be read", team{err: errUnreachable}, other, false, errUnreachable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(Env, named.String())
			admitted, err := New(tc.team).Admits(t.Context(), tc.account)
			if !errors.Is(err, tc.err) {
				t.Fatalf("got error %v, want %v", err, tc.err)
			}
			if admitted != tc.admitted {
				t.Fatalf("admitted: %v, want %v", admitted, tc.admitted)
			}
		})
	}
}
