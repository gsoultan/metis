// Package platformadmins decides who may change what every organization on an
// installation shares.
//
// That is the platform team: its owner, and the super administrators the owner
// added, held in the main database where no organization's administrator can
// write. The accounts the operator names in Env are admitted as well, with the
// owner's authority, whatever the team says: that list is the way back in when
// the owner's account is lost, and it is how an operator chooses the first
// owner.
//
// An administrator of an organization is not admitted, whatever the
// installation's size: running the platform is a place on the team, not a role
// an organization grants.
//
// One decision, asked in two places: the endpoint gate on what every
// organization shares, and the account service, which asks it before a role
// that acts in every organization is granted or taken away.
package platformadmins

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/envvar"
	"github.com/rs/zerolog/log"
)

// Env names the accounts the operator puts above the platform team: the
// account ids, comma-separated. The first of them that exists becomes the
// owner of an installation that has none. Account ids rather than usernames,
// because an administrator can rename an account in their organization, and
// could otherwise give one of theirs a listed name.
const Env = "METIS_PLATFORM_ADMINS"

// Team says what an account is on the platform team: its owner, a super
// administrator, or "" for an account that is not on it.
type Team interface {
	PlatformRole(ctx context.Context, account uuid.UUID) (string, error)
}

// Gate is the operator's list, read once, and the team.
type Gate struct {
	team  Team
	named map[uuid.UUID]struct{}
	order []uuid.UUID
}

// New reads Env once, here, so a mistyped entry is reported once per gate
// rather than once per request.
func New(team Team) *Gate {
	order := ParseOrdered(envvar.Get(Env))
	named := make(map[uuid.UUID]struct{}, len(order))
	for _, id := range order {
		named[id] = struct{}{}
	}
	return &Gate{team: team, named: named, order: order}
}

// Admits reports whether the account with this id may change what every
// organization shares. uuid.Nil is somebody with no account here, and is never
// admitted.
//
// An error means the team could not be read. Not knowing whether somebody is
// on it is not knowing whether this is allowed, so every caller refuses on one.
func (g *Gate) Admits(ctx context.Context, account uuid.UUID) (bool, error) {
	if account == uuid.Nil {
		return false, nil
	}
	if g.Named(account) {
		return true, nil
	}
	role, err := g.team.PlatformRole(ctx, account)
	if err != nil {
		return false, fmt.Errorf("could not tell whether you are on the platform team: %w", err)
	}
	return role != "", nil
}

// Named reports whether the operator names the account in Env.
func (g *Gate) Named(account uuid.UUID) bool {
	_, named := g.named[account]
	return named && account != uuid.Nil
}

// Order is the accounts the operator names, in the order Env lists them.
func (g *Gate) Order() []uuid.UUID {
	return append([]uuid.UUID(nil), g.order...)
}

// Parse reads the operator's list into a set. See ParseOrdered.
func Parse(list string) map[uuid.UUID]struct{} {
	named := make(map[uuid.UUID]struct{})
	for _, id := range ParseOrdered(list) {
		named[id] = struct{}{}
	}
	return named
}

// ParseOrdered reads the operator's list in its order, each account once. An
// entry that is not an account id is reported by position rather than echoed,
// since what was mistakenly put there may be somebody's name or email, and
// ignored: it names nobody. The nil id is ignored too — it would otherwise name
// everybody with no account here.
func ParseOrdered(list string) []uuid.UUID {
	var order []uuid.UUID
	seen := make(map[uuid.UUID]struct{})
	for position, entry := range strings.Split(list, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		id, err := uuid.Parse(entry)
		if err != nil || id == uuid.Nil {
			log.Warn().Str("setting", Env).Int("entry", position+1).
				Msg("Ignoring an entry that is not an account id; platform administrators are named by account id")
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		order = append(order, id)
	}
	return order
}

type admittedKey struct{}

// WithAdmitted marks a request the platform gate admitted. A context value,
// so nothing a request carries can set it: only the gate, after it asked.
func WithAdmitted(ctx context.Context) context.Context {
	return context.WithValue(ctx, admittedKey{}, true)
}

// Admitted reports whether the platform gate admitted this request: the
// second lock of what every organization shares, so that a route wired
// without the gate refuses rather than opens.
func Admitted(ctx context.Context) bool {
	admitted, ok := ctx.Value(admittedKey{}).(bool)
	return ok && admitted
}
