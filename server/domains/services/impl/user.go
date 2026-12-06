package impl

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/internal/pkg/auth"
	"github.com/gsoultan/metis/internal/pkg/loginthrottle"
	"github.com/gsoultan/metis/internal/pkg/platformadmins"
	"github.com/gsoultan/metis/server/domains/adapters"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services/contracts"
	"github.com/gsoultan/metis/server/repositories"
	"golang.org/x/crypto/bcrypt"
)

type userService struct {
	repo      repositories.Repository
	jwtSecret []byte
	// principals is a short-lived cache of who a token belongs to. Validating
	// one read the account twice, each read preloading organizations and
	// projects — about six queries before a request reached its handler. See
	// principal_cache.go for why the lifetime is seconds rather than minutes.
	principals *principalCache
	// placements is the same idea for a sign-in through an identity provider:
	// which account an identity is, and where its claim places it. See
	// identity_placement_cache.go.
	placements *placementCache
	// throttle slows repeated failed sign-ins for one account. The HTTP rate
	// limiter bounds requests per address, which credential stuffing spreads
	// across; this bounds them per account, which it cannot.
	throttle *loginthrottle.Throttle
	// platform decides who may change a role held in every organization: the
	// same decision, over the same operator's list, as the gate on what every
	// organization runs.
	platform *platformadmins.Gate
	// secondFactor is whether every password sign-in asks for a code from an
	// authenticator app, or only an account's that set one up.
	secondFactor SecondFactorPolicy
	// codes slows repeated wrong codes for one account, as throttle slows
	// wrong passwords. Kept apart, so a burst of wrong passwords from
	// somebody else does not lock the owner out of typing their code.
	codes *loginthrottle.Throttle
	// credentials, when set, holds every account's password and second
	// factor instead of the engine's own columns. See credentials.go.
	credentials Credentials
}

// WithPlatformTeam sets the platform team the service asks before a role held
// in every organization is changed. Built without it, the service reads the
// team from its repository itself.
func WithPlatformTeam(team platformadmins.Team) UserServiceOption {
	return func(s *userService) { s.platform = platformadmins.New(team) }
}

// PrincipalsForgetter is what drops every resolved caller the user service
// remembers, or nil for another implementation.
func PrincipalsForgetter(users contracts.UserService) func() {
	if s, ok := users.(*userService); ok {
		return s.principals.forgetAll
	}
	return nil
}

// platformTeamOf is the team over the repository's, or one that cannot be
// read, which admits only whom the operator names.
func platformTeamOf(repo repositories.Repository) platformadmins.Team {
	if repo == nil || repo.PlatformTeam() == nil || repo.Organization() == nil || repo.UnitOfWork() == nil {
		return NewUnavailablePlatformTeamService()
	}
	return NewPlatformTeamService(repo.PlatformTeam(), repo.Organization(), repo.UnitOfWork())
}

// UserServiceOption changes what the user service is built with.
type UserServiceOption func(*userService)

// WithSecondFactorPolicy sets whether every password sign-in asks for a code.
// Built without it, the policy is SecondFactorOptional.
func WithSecondFactorPolicy(policy SecondFactorPolicy) UserServiceOption {
	return func(s *userService) { s.secondFactor = policy }
}

func NewUserService(repo repositories.Repository, jwtSecret string, options ...UserServiceOption) contracts.UserService {
	s := &userService{
		repo:       repo,
		jwtSecret:  []byte(jwtSecret),
		principals: newPrincipalCache(),
		placements: newPlacementCache(),
		throttle:   loginthrottle.New(),
		platform:   platformadmins.New(platformTeamOf(repo)),
		codes:      loginthrottle.New(),
	}
	for _, option := range options {
		option(s)
	}
	return s
}

func (s *userService) GetUser(ctx context.Context, id uuid.UUID) (entities.User, error) {
	m, err := s.repo.User().Get(ctx, id)
	if err != nil {
		return entities.User{}, err
	}
	if err := requireAccountVisible(ctx, m); err != nil {
		return entities.User{}, err
	}
	return withRolesHere(adapters.UserEntityAdapter{Model: m}.ToEntity(), entities.ActingOrganization(ctx)), nil
}

func (s *userService) GetUserByUsername(ctx context.Context, username string) (entities.User, error) {
	m, err := s.repo.User().GetByUsername(ctx, username)
	if err != nil {
		return entities.User{}, err
	}
	return adapters.UserEntityAdapter{Model: m}.ToEntity(), nil
}

// ListUsers lists an organization's accounts, each with the roles it holds in
// every organization and the ones it holds in this one — never what it holds
// in another organization it also belongs to.
func (s *userService) ListUsers(ctx context.Context, organizationID uuid.UUID) ([]entities.User, error) {
	ms, err := s.repo.User().ListByOrganization(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	// The repository lists the organization the request is for, whatever was
	// asked; system work lists the one asked for.
	listed := entities.ActingOrganization(ctx)
	if listed == uuid.Nil {
		listed = organizationID
	}
	res := make([]entities.User, len(ms))
	for i, m := range ms {
		res[i] = withRolesHere(adapters.UserEntityAdapter{Model: m}.ToEntity(), listed)
	}
	return res, nil
}

func (s *userService) CreateUser(ctx context.Context, u entities.User, password string) error {
	// The organizations arrive in the request body, so an administrator of one
	// tenant could otherwise mint an account inside another. Being an admin
	// grants authority over your own organization, not over every organization.
	if err := requireOwnOrganizations(ctx, u.Organizations); err != nil {
		return err
	}
	// A role on the account acts in every organization it will belong to, so
	// it is the platform's to give. A role in the organization the request is
	// for is that organization's administrators'.
	if len(u.Roles) > 0 {
		if err := s.requireGlobalRoleAuthority(ctx); err != nil {
			return err
		}
	}
	rolesHere, err := rolesForNewMember(ctx, u)
	if err != nil {
		return err
	}
	u.RolesByOrganization = rolesHere
	// The same floor a reset and a change apply. Without it an integration
	// could create an account with an empty password, which then signed in
	// with an empty password; only the UI's form refused one.
	if err := checkNewPassword(password); err != nil {
		return err
	}

	hash := []byte(unusablePasswordHash)
	if s.credentials == nil {
		if hash, err = bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost); err != nil {
			return fmt.Errorf("failed to hash password: %w", err)
		}
	}

	if u.ID == uuid.Nil {
		u.ID = uuid.Must(uuid.NewV7())
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now()
	}

	if err := s.repo.User().Create(ctx, adapters.UserModelAdapter{User: u}.ToModel(), string(hash)); err != nil {
		return err
	}
	if s.credentials != nil {
		// The account and its password are one request: one that cannot be
		// given its password is not left behind unable to sign in.
		if err := s.credentials.SetPassword(ctx, u.ID, password); err != nil {
			if derr := s.repo.User().Delete(ctx, u.ID); derr != nil {
				return errors.Join(fmt.Errorf("could not set the new account's password: %w", err),
					fmt.Errorf("and could not remove the account again: %w", derr))
			}
			return fmt.Errorf("could not set the new account's password, so it was not created: %w", err)
		}
	}
	memberOf := make([]uuid.UUID, 0, len(u.Organizations))
	for _, organization := range u.Organizations {
		if organization != nil {
			memberOf = append(memberOf, organization.ID)
		}
	}
	traceAccountChange(ctx, accountCreated, u.ID, u.Username, accountRoles{},
		accountRoles{global: u.Roles, byOrganization: u.RolesByOrganization}.in(memberOf))
	return nil
}

// dummyHash is compared against when no user matches, so that a login attempt
// costs the same whether or not the account exists.
//
// bcrypt of "" at the default cost; the value is irrelevant, only the work is.
var dummyHash = []byte("$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy")

// Login is a password sign-in that ends in a session, for the callers that
// have no way to ask for a code: it is refused, with ErrSecondFactorRequired,
// for an account that a code is asked of. The HTTP sign-in is SignIn.
func (s *userService) Login(ctx context.Context, username, password string) (entities.User, string, error) {
	signIn, err := s.SignIn(ctx, username, password)
	if err != nil {
		return entities.User{}, "", err
	}
	if signIn.Next != entities.SignInDone {
		return entities.User{}, "", ErrSecondFactorRequired
	}
	return signIn.User, signIn.Token, nil
}

// checkPassword returns the account a username and password are, or the
// same refusal whichever of them was wrong.
func (s *userService) checkPassword(ctx context.Context, username, password string) (entities.User, error) {
	// A failed login must not reveal whether the account exists.
	//
	// This previously returned the repository's error verbatim, so a missing
	// account answered "could not get user: record not found" while a wrong
	// password answered "invalid credentials" — enough to enumerate every
	// username on the system by reading the error text.
	//
	// The comparison still runs when no user is found, against a fixed hash, so
	// the two paths also cost roughly the same amount of time. Returning early
	// would leave a timing signal saying the same thing more quietly.
	// Checked before the account is looked up, so a throttled attempt costs the
	// same whether the account exists or not — the same reason the dummy hash
	// below exists.
	if retry, wait := s.throttle.RetryAfter(username, time.Now()); wait {
		return entities.User{}, fmt.Errorf("%w: too many failed attempts, try again in %s",
			auth.ErrAuthenticationFailed, retry.Round(time.Second))
	}

	mu, hash, err := s.repo.User().GetWithPasswordByUsername(ctx, username)
	if err != nil {
		// The result is deliberately unused: this compare exists only so that a
		// missing account costs the same time as a wrong password. Checking it
		// would be checking that a fake hash failed to match, which it always
		// does.
		//nolint:errcheck // deliberate: equalises timing, result is meaningless
		// #nosec G104 -- same reason: checking the result would be checking that
		// a fake hash failed to match, which it always does.
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		// Counted even though no account matched: not counting would let an
		// attacker probe usernames for free and only pay once they found a
		// real one, which is the enumeration this path already guards against.
		s.throttle.Failed(username, time.Now())
		return entities.User{}, fmt.Errorf("%w: invalid credentials", auth.ErrAuthenticationFailed)
	}
	u := adapters.UserEntityAdapter{Model: mu}.ToEntity()

	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		s.throttle.Failed(username, time.Now())
		return entities.User{}, fmt.Errorf("%w: invalid credentials", auth.ErrAuthenticationFailed)
	}
	// The correct password ends the sequence, whatever came before it.
	s.throttle.Succeeded(username)
	if err := s.refuseSuspendedSignIn(ctx, u); err != nil {
		return entities.User{}, err
	}
	return u, nil
}

// refuseSuspendedSignIn refuses an account every organization of which the
// platform team suspended: there is nowhere left for it to work. Said only
// after the password matched, so it tells nobody else whose account it is. The
// platform team signs in whatever its organizations are.
func (s *userService) refuseSuspendedSignIn(ctx context.Context, u entities.User) error {
	suspended, err := s.suspendedMemberships(ctx, u)
	if err != nil || len(suspended) == 0 || len(suspended) < len(u.Organizations) {
		return err
	}
	if onTeam, err := s.platform.Admits(ctx, u.ID); err != nil || onTeam {
		return err
	}
	return apierr.Forbiddenf("your organization is suspended by the platform team; nobody signs in to it until it is reactivated")
}

// mintSession signs a session for an account, saying how its owner proved
// who they were.
func (s *userService) mintSession(u entities.User, methods ...string) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":        u.ID.String(),
		"username":   u.Username,
		"roles":      u.Roles,
		claimMethods: methods,
		"exp":        now.Add(time.Hour * 24).Unix(), // 24 hours
		"iat":        now.Unix(),
	})
	tokenString, err := token.SignedString(s.jwtSecret)
	if err != nil {
		return "", fmt.Errorf("failed to sign token: %w", err)
	}
	return tokenString, nil
}

func (s *userService) ValidateToken(ctx context.Context, tokenString string) (entities.User, error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return s.jwtSecret, nil
	})

	if err != nil {
		return entities.User{}, fmt.Errorf("invalid token: %w", err)
	}

	if claims, ok := token.Claims.(jwt.MapClaims); ok && token.Valid {
		sub, ok := claims["sub"].(string)
		if !ok {
			return entities.User{}, fmt.Errorf("invalid token: missing subject")
		}

		userID, err := uuid.Parse(sub)
		if err != nil {
			return entities.User{}, fmt.Errorf("invalid token: invalid user id")
		}

		principal, err := s.resolvePrincipal(ctx, userID)
		if err != nil {
			return entities.User{}, err
		}
		if err := rejectIfIssuedBeforeCredentialsChanged(principal.tokensValidFrom, claims); err != nil {
			return entities.User{}, err
		}
		// Checked after the account is read, so a refusal here is for a real
		// account's real session that lacks the code, never a probe.
		if s.secondFactor == SecondFactorRequired && !provedWithCode(claims) {
			return entities.User{}, errSessionWithoutCode
		}
		return principal.user, nil
	}

	return entities.User{}, fmt.Errorf("invalid token")
}

// UpdateUser applies an edit to an existing user without disturbing what the
// edit did not mention.
//
// The request carries a whole entities.User and the repository writes it with
// GORM's Save, which sets every column. Applying that directly meant a profile
// edit — which sends no username, because it is not editable, and no password,
// because that has its own screen — blanked both, along with anything else the
// caller left out. The account was then unreachable: no username to log in
// with and no password hash to check, and if it was the only administrator the
// installation was locked out for good.
//
// So the incoming user is merged onto the stored one. A field that carries a
// value replaces the stored one, including an empty string where clearing is a
// legitimate edit — a name can be removed. The exceptions are the two that
// cannot be recovered from: an empty username is read as "not supplied" rather
// than as a request to remove the login identity, and the password hash is not
// reachable from here at all. Roles distinguish absent from empty, since JSON
// decodes a missing list to nil and an explicit [] to an empty one, so a client
// that knows nothing about roles cannot strip them.
func (s *userService) UpdateUser(ctx context.Context, u entities.User) error {
	if u.ID == uuid.Nil {
		return fmt.Errorf("user id is required")
	}

	stored, err := s.repo.User().Get(ctx, u.ID)
	if err != nil {
		return fmt.Errorf("could not load the user being updated: %w", err)
	}
	if err := requireAccountAuthority(ctx, stored); err != nil {
		return err
	}
	if u.Roles != nil && !sameRoles(stored.Roles, u.Roles) {
		if err := s.requireGlobalRoleAuthority(ctx); err != nil {
			return err
		}
	}
	if losesAdministrator(stored.Roles, u.Roles) {
		if err := s.requireAnotherAdministrator(ctx, stored, administeredOnlyThroughGlobalRole(stored)); err != nil {
			return err
		}
		if err := s.requireAnotherGlobalAdministrator(ctx, stored); err != nil {
			return err
		}
	}

	// What the account held, and whether this changes it, are told before
	// the stored copy is written over.
	before, rolesChange := rolesOf(stored), u.Roles != nil && !sameRoles(stored.Roles, u.Roles)

	stored.FullName = u.FullName
	stored.DisplayName = u.DisplayName
	stored.Email = u.Email
	if u.Username != "" {
		stored.Username = u.Username
	}
	if u.Roles != nil {
		stored.Roles = u.Roles
	}
	if u.Organization != nil {
		stored.Organization = u.Organization.Name
	}

	if err := s.repo.User().Update(ctx, stored); err != nil {
		return err
	}
	// An update can change roles, which is an authorization decision; a cached
	// caller would keep the ones they had.
	s.principals.forget(u.ID)
	if rolesChange {
		traceAccountChange(ctx, accountRolesChanged, u.ID, stored.Username, before, rolesOf(stored))
	}
	return nil
}

// MinPasswordLength is the shortest password SetPassword will store.
//
// Short enough not to be an obstacle, long enough that a reset does not hand
// back something worse than what it replaced.
const MinPasswordLength = 8

// ChangePassword rotates one account's password after checking the current one.
//
// The current-password check is the whole point, and it is why this does not
// simply call SetPassword: without it, a stolen session token is not a
// temporary compromise but a permanent one, because the attacker can lock the
// owner out of their own account. Session theft should cost the attacker
// access until the token expires, not the account.
//
// The user is identified by ID rather than username: the ID comes from the
// authenticated session, while a username comes from the request body. Taking
// the name from the caller would let any signed-in user change anybody's
// password by naming them.
func (s *userService) ChangePassword(ctx context.Context, userID uuid.UUID, currentPassword, newPassword string) error {
	if s.credentials != nil {
		return ErrSignInIsElsewhere
	}
	if len(strings.TrimSpace(newPassword)) < MinPasswordLength {
		return apierr.Invalidf("password must be at least %d characters", MinPasswordLength)
	}
	// Rotating to the same value reads as success but changes nothing, which is
	// exactly wrong after a suspected compromise: the user believes they have
	// locked the attacker out.
	if currentPassword == newPassword {
		return apierr.Invalidf("the new password must be different from the current one")
	}

	mu, hash, err := s.repo.User().GetWithPasswordByID(ctx, userID)
	if err != nil {
		// The ID came from a validated session, so this is a deleted account
		// rather than a guess. Nothing to disclose, and nothing to equalise.
		return fmt.Errorf("%w: invalid credentials", auth.ErrAuthenticationFailed)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(currentPassword)); err != nil {
		return fmt.Errorf("%w: invalid credentials", auth.ErrAuthenticationFailed)
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("could not hash the new password: %w", err)
	}
	if err := s.repo.User().SetPasswordHash(ctx, uuid.UUID(mu.ID), string(newHash)); err != nil {
		return err
	}
	// Ending the old sessions is the point of the change. A cached credential
	// cutoff would keep honouring them for the life of the entry.
	s.principals.forget(uuid.UUID(mu.ID))
	return nil
}

// SetPassword replaces an account's password. It is what --reset-password
// runs, and nothing else calls it: the line it logs says so.
//
// There was no way to change one at all: the only path that wrote a hash was
// Create. A forgotten password therefore had no answer for the person who
// forgot it or for an administrator, and since there is no default account by
// design, an installation with one administrator became unreachable for good.
//
// An account that signs in through an identity provider is refused, naming
// the provider. Its password is the provider's to reset. One set here would be
// a second way in that the provider does not control: it would keep working
// after the provider disabled the person, and skip whatever the provider asks
// for at sign-in.
func (s *userService) SetPassword(ctx context.Context, username, newPassword string) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return fmt.Errorf("a username is required")
	}
	if len(strings.TrimSpace(newPassword)) < MinPasswordLength {
		return fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}

	user, err := s.repo.User().GetByUsername(ctx, username)
	if err != nil {
		return fmt.Errorf("no such user %q", username)
	}
	if issuer := user.IdentityIssuer; issuer != nil && *issuer != "" {
		return fmt.Errorf("%q signs in through the identity provider %s, which holds its password; reset it there — "+
			"a password set here would be a second way in that the provider does not control", username, *issuer)
	}

	if err := s.storePassword(ctx, uuid.UUID(user.ID), newPassword); err != nil {
		return err
	}
	s.principals.forget(uuid.UUID(user.ID))
	// Nothing but --reset-password calls this, and whoever can run it can
	// take any local account's sign-in — an administrator's among them. So
	// it is said, in the shape a change of role is said in: whose account,
	// what it holds, and that it was done on the server by nobody signed in.
	held := rolesOf(user)
	traceUnattended(madeThroughResetPassword, accountResetOnServer, uuid.Nil, uuid.UUID(user.ID), user.Username, held, held)
	return nil
}

// losesAdministrator reports whether an update takes the administrator role
// away. A nil list leaves the roles as they are.
func losesAdministrator(current, requested []string) bool {
	return requested != nil &&
		entities.HasRole(current, entities.RoleAdmin) &&
		!entities.HasRole(requested, entities.RoleAdmin)
}

// DeleteUser removes an account the caller has authority over.
//
// An account holding a role in every organization takes that role with it
// from every organization, so deleting one is a platform administrator's, as
// taking the role away would be.
//
// The last-administrator check reads, then the delete writes, without a lock
// between them: two administrators deleting each other at the same instant
// could both see the other one still there. That needs both to be each
// other's only colleague and to act within milliseconds; the ordinary case —
// somebody removing the last administrator, often themselves — is refused.
func (s *userService) DeleteUser(ctx context.Context, id uuid.UUID) error {
	stored, err := s.repo.User().Get(ctx, id)
	if err != nil {
		return err
	}
	if err := requireAccountAuthority(ctx, stored); err != nil {
		return err
	}
	if holdsBuiltInRole(stored.Roles) {
		if err := s.requireGlobalRoleAuthority(ctx); err != nil {
			return err
		}
	}
	if err := s.requireAnotherAdministrator(ctx, stored, administeredOrganizations(stored)); err != nil {
		return err
	}
	if entities.HasRole(stored.Roles, entities.RoleAdmin) {
		if err := s.requireAnotherGlobalAdministrator(ctx, stored); err != nil {
			return err
		}
	}
	if err := s.refuseDeletingThePlatformOwner(ctx, id); err != nil {
		return err
	}
	if err := s.repo.User().Delete(ctx, id); err != nil {
		return err
	}
	s.principals.forget(id)
	traceAccountChange(ctx, accountDeleted, id, stored.Username, rolesOf(stored).in(membershipsOf(stored)), accountRoles{})
	return nil
}

// refuseDeletingThePlatformOwner keeps the account that decides who runs the
// platform: a deleted account keeps its place on the team and can no longer
// sign in to use it, which would leave the installation with an owner nobody
// is. The ownership is handed on first.
func (s *userService) refuseDeletingThePlatformOwner(ctx context.Context, id uuid.UUID) error {
	team := s.repo.PlatformTeam()
	if team == nil {
		return nil
	}
	role, err := team.RoleOf(ctx, id)
	if err != nil {
		return err
	}
	if role == entities.PlatformOwner {
		return apierr.Invalidf("this account owns the platform; the owner hands the ownership to a super administrator " +
			"from Global, Platform team, before the account can be deleted")
	}
	return nil
}

// rejectIfIssuedBeforeCredentialsChanged refuses a token minted before this
// account's password last changed.
//
// A signature check alone says the token was issued by us, not that it should
// still be honoured. Without this, changing a password stopped the old password
// working and left every token created with it valid for the rest of its
// 24-hour life — so somebody changing their password *because they believe they
// are compromised* achieved nothing against the attacker already holding a
// session. That is the one thing they were trying to do.
//
// Reads the cutoff from the database rather than trusting a claim, because a
// claim is exactly what an attacker holding a token already controls the
// contents of.
// resolvePrincipal reads the account behind a token, through a short-lived
// cache.
//
// One read now serves both the credential cutoff and the caller identity; it
// used to be two, each preloading the same associations.
func (s *userService) resolvePrincipal(ctx context.Context, userID uuid.UUID) (cachedPrincipal, error) {
	if cached, ok := s.principals.get(userID); ok {
		return cached, nil
	}
	mu, _, err := s.repo.User().GetWithPasswordByID(ctx, userID)
	if err != nil {
		return cachedPrincipal{}, fmt.Errorf("invalid token: no such user")
	}
	user := adapters.UserEntityAdapter{Model: mu}.ToEntity()
	// The roles the account's groups grant act like its own in each group's
	// organization. Read here, with the account, so every way a request is
	// authenticated sees them and the cache holds them for the same few
	// seconds. A failure to read them fails the request, as a failure to read
	// the account does.
	fromGroups, err := s.repo.User().GroupRolesByOrganization(ctx, userID)
	if err != nil {
		return cachedPrincipal{}, fmt.Errorf("could not read the account's roles: %w", err)
	}
	user.GroupRolesByOrganization = fromGroups
	if err := s.withAssignments(ctx, &user); err != nil {
		return cachedPrincipal{}, err
	}
	suspended, err := s.suspendedMemberships(ctx, user)
	if err != nil {
		return cachedPrincipal{}, err
	}
	user.SuspendedOrganizations = suspended
	s.principals.put(userID, user, mu.TokensValidFrom)
	return cachedPrincipal{user: user, tokensValidFrom: mu.TokensValidFrom}, nil
}

// withAssignments lets a platform team member into the organizations they
// assigned themselves to, with the role each assignment gives, while it is
// open. One that ends stops letting them in within the few seconds a
// principal is cached.
func (s *userService) withAssignments(ctx context.Context, user *entities.User) error {
	assigned, err := s.repo.PlatformAssignment().Open(ctx, user.ID, time.Now())
	if err != nil {
		return fmt.Errorf("could not read the account's assignments: %w", err)
	}
	if len(assigned) == 0 {
		return nil
	}
	user.AssignedRolesByOrganization = make(map[uuid.UUID][]string, len(assigned))
	for _, a := range assigned {
		user.AssignedRolesByOrganization[a.OrganizationID] = []string{a.Role}
		if !slices.ContainsFunc(user.Organizations, func(o *entities.Organization) bool {
			return o != nil && o.ID == a.OrganizationID
		}) {
			user.Organizations = append(user.Organizations, &entities.Organization{ID: a.OrganizationID})
		}
	}
	return nil
}

// suspendedMemberships is the account's organizations the platform team
// suspended. The tenant resolver refuses a request for one of them.
func (s *userService) suspendedMemberships(ctx context.Context, user entities.User) ([]uuid.UUID, error) {
	if len(user.Organizations) == 0 {
		return nil, nil
	}
	suspended, err := s.repo.Organization().SuspendedIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("could not read the suspended organizations: %w", err)
	}
	if len(suspended) == 0 {
		return nil, nil
	}
	var out []uuid.UUID
	for _, o := range user.Organizations {
		if o != nil && slices.Contains(suspended, o.ID) {
			out = append(out, o.ID)
		}
	}
	return out, nil
}

// rejectIfIssuedBeforeCredentialsChanged refuses a token minted before the
// account's credentials last changed. Pure, over what resolvePrincipal read.
func rejectIfIssuedBeforeCredentialsChanged(tokensValidFrom *time.Time, claims jwt.MapClaims) error {
	if tokensValidFrom == nil {
		// An account whose password has not changed since the column was
		// added. Nothing to compare against, and filling it in on upgrade
		// would have signed everybody out.
		return nil
	}

	issued, err := claims.GetIssuedAt()
	if err != nil || issued == nil {
		// Every token this service mints carries iat. One that does not is
		// either older than this field or not ours to reason about, and an
		// account that has had a credential change is not the place to be
		// generous.
		return fmt.Errorf("invalid token: no issued-at to check against the credential change")
	}

	// Strictly before: a token minted in the same second as the change is the
	// one the user is about to be handed, and refusing it would sign them out
	// of the session they just re-authenticated.
	if issued.Unix() < tokensValidFrom.Unix() {
		return fmt.Errorf("invalid token: issued before the password was changed")
	}
	return nil
}
