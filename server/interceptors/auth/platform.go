package auth

import (
	"context"

	"github.com/go-kit/kit/endpoint"
	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	pkgauth "github.com/gsoultan/metis/internal/pkg/auth"
	"github.com/gsoultan/metis/internal/pkg/platformadmins"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/interceptors/contracts"
)

// PlatformAdministratorsEnv names the accounts the operator puts above the
// platform team: the account ids, comma-separated. They are admitted with the
// owner's authority whatever the team says, and the first of them that exists
// becomes the owner of an installation that has none.
//
// An operator setting beside the team, because the team is granted through the
// API, and when the owner's account is lost whoever runs the installation is
// the only party left above it. Account ids rather than usernames, because an
// administrator can rename an account in their organization, and could
// otherwise give one of theirs a listed name.
const PlatformAdministratorsEnv = platformadmins.Env

// platformAdministratorGate admits a caller to what every organization on the
// installation shares: the platform team — its owner and super
// administrators — and the accounts the operator names. An organization's
// administrator is not admitted, however few organizations there are.
type platformAdministratorGate struct {
	gate *platformadmins.Gate
}

// NewRequirePlatformAdministrator reads PlatformAdministratorsEnv once, here.
// It answers for the caller alone, so it belongs after authentication.
func NewRequirePlatformAdministrator(team platformadmins.Team) contracts.EndpointInterceptor {
	return &platformAdministratorGate{gate: platformadmins.New(team)}
}

func (g *platformAdministratorGate) Intercept(next endpoint.Endpoint) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		caller, local := accountID(ctx)
		admitted, err := g.gate.Admits(ctx, caller)
		if err != nil {
			// Refused rather than admitted: not knowing whether the
			// installation is shared is not knowing whether this is allowed.
			return nil, err
		}
		if admitted {
			return next(platformadmins.WithAdmitted(ctx), request)
		}
		return nil, notAPlatformAdministrator(caller, local)
	}
}

// notAPlatformAdministrator names who can grant this and what to hand them.
func notAPlatformAdministrator(caller uuid.UUID, local bool) error {
	account := "a local account's id"
	if local {
		account = "your account id, " + caller.String() + ","
	}
	return apierr.Forbiddenf("this changes what every organization on this installation runs, so it is for the "+
		"platform team only: the platform owner adds super administrators from Global, Platform team, and whoever "+
		"operates the installation can name you by adding %s to %s", account, PlatformAdministratorsEnv)
}

// accountID is the signed-in caller's local account id. An OIDC principal has
// none, and so cannot be named.
func accountID(ctx context.Context) (uuid.UUID, bool) {
	switch u := ctx.Value(pkgauth.UserContextKey).(type) {
	case entities.User:
		return u.ID, u.ID != uuid.Nil
	case *entities.User:
		if u != nil {
			return u.ID, u.ID != uuid.Nil
		}
	}
	return uuid.Nil, false
}
