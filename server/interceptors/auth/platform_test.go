package auth

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	pkgauth "github.com/gsoultan/metis/internal/pkg/auth"
	"github.com/gsoultan/metis/server/domains/entities"
)

// team is a fixed platform team, or one that cannot be read.
type team struct {
	roles map[uuid.UUID]string
	err   error
}

func (t team) PlatformRole(_ context.Context, account uuid.UUID) (string, error) {
	return t.roles[account], t.err
}

func signedIn(principal any) context.Context {
	return context.WithValue(context.Background(), pkgauth.UserContextKey, principal)
}

func TestThePlatformAdministratorGate(t *testing.T) {
	named := uuid.New()
	other := uuid.New()
	superAdmin := uuid.New()
	onTeam := team{roles: map[uuid.UUID]string{superAdmin: entities.PlatformSuperAdmin}}
	errUnreachable := errors.New("database unreachable")

	cases := []struct {
		name   string
		team   team
		caller context.Context
		// admitted, or else the refusal wanted and what it must say.
		admitted bool
		want     error
		says     []string
	}{
		{
			name:     "an account the operator names",
			team:     onTeam,
			caller:   signedIn(entities.User{ID: named}),
			admitted: true,
		},
		{
			name:     "named, carried by pointer",
			team:     onTeam,
			caller:   signedIn(&entities.User{ID: named}),
			admitted: true,
		},
		{
			name:     "a super administrator",
			team:     onTeam,
			caller:   signedIn(entities.User{ID: superAdmin}),
			admitted: true,
		},
		{
			name:   "an administrator who is not on the team",
			team:   onTeam,
			caller: signedIn(entities.User{ID: other}),
			want:   apierr.ErrForbidden,
			says:   []string{PlatformAdministratorsEnv, other.String()},
		},
		{
			// An identity provider's sign-in reaches here as the account linked
			// to it, which the operator can name like any other. Anything that is
			// still not an account cannot be named, whatever it claims.
			name:   "a principal that is not an account",
			team:   onTeam,
			caller: signedIn(entities.IdentityClaims{Issuer: "https://idp.example", Subject: named.String()}),
			want:   apierr.ErrForbidden,
			says:   []string{PlatformAdministratorsEnv, "a local account's id"},
		},
		{
			name:   "a team that cannot be read",
			team:   team{err: errUnreachable},
			caller: signedIn(entities.User{ID: other}),
			want:   errUnreachable,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(PlatformAdministratorsEnv, named.String())
			reached := false
			guarded := NewRequirePlatformAdministrator(tc.team).Intercept(func(context.Context, any) (any, error) {
				reached = true
				return "ok", nil
			})

			_, err := guarded(tc.caller, nil)
			if tc.admitted {
				if err != nil || !reached {
					t.Fatalf("refused (%v), want admitted", err)
				}
				return
			}
			if reached {
				t.Fatal("the endpoint ran for a caller the gate should have refused")
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			for _, part := range tc.says {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("the refusal does not say %q: %v", part, err)
				}
			}
		})
	}
}
