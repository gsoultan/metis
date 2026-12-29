package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-kit/kit/endpoint"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/internal/pkg/auth"
	"github.com/gsoultan/metis/internal/pkg/peopletoken"
	"github.com/gsoultan/metis/internal/pkg/redaction"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/interceptors/contracts"
	"github.com/rs/zerolog/log"
)

// endpointAuthInterceptor verifies the JWT token from context (extracted in transport).
type endpointAuthInterceptor struct{}

func NewEndpointAuthInterceptor() contracts.EndpointInterceptor {
	return &endpointAuthInterceptor{}
}

func (i *endpointAuthInterceptor) Intercept(next endpoint.Endpoint) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		user := ctx.Value(auth.UserContextKey)
		if user == nil {
			return nil, auth.ErrUnauthorized
		}
		return next(ctx, request)
	}
}

// httpAuthInterceptor extracts the user from the Authorization header and puts it in the context.
type httpAuthInterceptor struct {
	strategy SecurityStrategy
}

func NewHTTPAuthInterceptor(strategy SecurityStrategy) contracts.TransportInterceptor {
	return &httpAuthInterceptor{strategy: strategy}
}

func (i *httpAuthInterceptor) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			next.ServeHTTP(w, r)
			return
		}

		token, ok := bearerTokenFromHeader(authHeader)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}

		u, err := i.strategy.Authenticate(r.Context(), token)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}

		ctx := context.WithValue(r.Context(), auth.UserContextKey, u)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// mandatoryHTTPAuthInterceptor is like httpAuthInterceptor but returns 401 on failure.
type mandatoryHTTPAuthInterceptor struct {
	strategy      SecurityStrategy
	publicPathSet map[string]struct{}
	// people authenticates People tokens, on People routes and nowhere else.
	// Nil refuses every People route but the sign-in.
	people SecurityStrategy
}

// PeoplePathPrefix is where every People route lives. A request beneath it is
// authenticated as a person or not at all; a request anywhere else as a User
// or not at all.
const PeoplePathPrefix = "/api/v1/people/"

// PeopleSignInPath is the one People route that takes no token: the one that
// hands it out.
const PeopleSignInPath = PeoplePathPrefix + "login"

// PeopleLinkReadPath and PeopleLinkCompletePath take no token either: the
// task link in the body is the credential, good for one task, once.
const (
	PeopleLinkReadPath     = PeoplePathPrefix + "links/read"
	PeopleLinkCompletePath = PeoplePathPrefix + "links/complete"
)

// peopleOpenPaths are the People routes that need no People token, matched
// exactly.
var peopleOpenPaths = map[string]bool{
	PeopleSignInPath:       true,
	PeopleLinkReadPath:     true,
	PeopleLinkCompletePath: true,
}

// publicPathPrefixes are the API paths that are public along with everything
// beneath them.
//
// Kept here rather than accepted as a parameter, and deliberately short: an
// exact-match list cannot go wrong, whereas a prefix that someone adds casually
// can open a whole subtree. Every entry must be justified in a comment and must
// end in a slash — without the slash, "/api/v1/hooks" would also make
// "/api/v1/hooksecrets" public.
var publicPathPrefixes = []string{
	// Webhook deliveries. A partner's webhook configuration screen has nowhere
	// to put a bearer token this engine would recognise; the token in the path
	// identifies the webhook and an HMAC signature over the body authenticates
	// it. Everything beneath this prefix is a single handler that verifies that
	// signature before it looks at anything.
	"/api/v1/hooks/",
}

func NewMandatoryHTTPAuthInterceptor(strategy SecurityStrategy, publicPaths []string) contracts.TransportInterceptor {
	return NewMandatoryHTTPAuthInterceptorWithPeople(strategy, nil, publicPaths)
}

// NewMandatoryHTTPAuthInterceptorWithPeople is NewMandatoryHTTPAuthInterceptor
// that also admits People on People routes, through people.
func NewMandatoryHTTPAuthInterceptorWithPeople(strategy, people SecurityStrategy, publicPaths []string) contracts.TransportInterceptor {
	publicPathSet := make(map[string]struct{}, len(publicPaths))
	for _, publicPath := range publicPaths {
		publicPathSet[publicPath] = struct{}{}
	}

	return &mandatoryHTTPAuthInterceptor{
		strategy:      strategy,
		publicPathSet: publicPathSet,
		people:        people,
	}
}

func (i *mandatoryHTTPAuthInterceptor) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only protect /api/ endpoints.
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}

		if strings.HasPrefix(r.URL.Path, PeoplePathPrefix) {
			i.servePerson(w, r, next)
			return
		}

		// Exclude public API endpoints
		if i.isPublicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		token, ok := bearerTokenFromHeader(authHeader)
		if !ok {
			http.Error(w, "Invalid auth header", http.StatusUnauthorized)
			return
		}

		// A People token or API key is refused here before any rule reads it. The
		// platform's rules would refuse it too, but by not recognising it;
		// saying so by its shape keeps that from resting on how they parse.
		if peopletoken.IsPeopleCredential(token) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		u, err := i.strategy.Authenticate(r.Context(), token)
		if err != nil {
			refuse(w, err)
			return
		}

		ctx := context.WithValue(r.Context(), auth.UserContextKey, u)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// servePerson admits a request to a People route: the sign-in and the task
// link routes as they are, and anything else only with a People token or one
// of the person's API keys. A User's token is refused here as a
// People token is refused everywhere else, so neither population can act on
// the other's routes.
func (i *mandatoryHTTPAuthInterceptor) servePerson(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if peopleOpenPaths[r.URL.Path] {
		next.ServeHTTP(w, r)
		return
	}
	token, ok := bearerTokenFromHeader(r.Header.Get("Authorization"))
	if !ok || i.people == nil || !peopletoken.IsPeopleCredential(token) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	// An inbox app names who it acts for; the header is read only for its
	// key, and is nothing on any other credential.
	ctx := r.Context()
	if strings.HasPrefix(token, peopletoken.InboxAppPrefix) {
		ctx = entities.WithActAs(ctx, r.Header.Get(peopletoken.ActAsHeader))
	}
	person, err := i.people.Authenticate(ctx, token)
	if err != nil {
		refuse(w, err)
		return
	}
	if p, ok := person.(entities.Person); ok {
		if p.ViaApp != nil {
			if why := appRefusal(*p.ViaApp, r.Method, r.URL.Path); why != "" {
				refuse(w, apierr.Forbiddenf("%s", why))
				return
			}
			ctx = entities.WithVia(ctx, entities.Via{Label: "inbox app " + p.ViaApp.Name, ID: p.ViaApp.ID})
		} else if p.ViaAPIKey {
			// A person's own key works their inbox and nothing else: what an
			// inbox app allowed everything reaches, and the devices the
			// person's app registers to be told of new work.
			if why := inboxRefusal(true, true, true, "a personal API key", r.Method, r.URL.Path); why != "" {
				refuse(w, apierr.Forbiddenf("%s", why))
				return
			}
			ctx = entities.WithVia(ctx, entities.Via{Label: "their personal API key", ID: p.APIKeyID})
		}
	}
	ctx = context.WithValue(ctx, auth.PersonContextKey, person)
	next.ServeHTTP(w, r.WithContext(ctx))
}

// appRefusal says why an inbox app may not make a request, or "" when it may.
//
// An app works one person's inbox: reading it always, claiming, releasing and
// completing only as its administrators allowed. Nothing else on the People
// routes is its to reach: not the person's keys, devices or links.
func appRefusal(app entities.ActingApp, method, path string) string {
	return inboxRefusal(app.CanClaim, app.CanComplete, false, "an inbox app", method, path)
}

// inboxRefusal says why a credential that works one person's inbox, called
// what in the reason, may not make a request, or "" when it may. devices lets
// it register, list and remove the person's push devices too.
func inboxRefusal(canClaim, canComplete, devices bool, what, method, path string) string {
	rest, ok := strings.CutPrefix(path, PeoplePathPrefix)
	if !ok {
		return what + " reaches only the People inbox"
	}
	parts := strings.Split(rest, "/")
	switch {
	case method == http.MethodGet && (rest == "me" || rest == "tasks" || rest == "projects"):
		return ""
	case devices && parts[0] == "devices" && (len(parts) == 1 && (method == http.MethodGet || method == http.MethodPost) ||
		len(parts) == 2 && method == http.MethodDelete):
		return ""
	case len(parts) == 2 && parts[0] == "tasks" && method == http.MethodGet:
		return ""
	case len(parts) == 3 && parts[0] == "tasks" && method == http.MethodPost && (parts[2] == "claim" || parts[2] == "release"):
		if !canClaim {
			return "this inbox app may not claim or release tasks; an administrator can allow it"
		}
		return ""
	case len(parts) == 3 && parts[0] == "tasks" && method == http.MethodPost && parts[2] == "complete":
		if !canComplete {
			return "this inbox app may not complete tasks; an administrator can allow it"
		}
		return ""
	}
	return what + " reaches only the person's inbox: their tasks, and claiming, releasing and completing them; sign in for the rest"
}

// refuse answers a request its token did not admit.
//
// A token that proves nothing is a 401: sign in again. One that proves who
// somebody is, for somebody nothing places in an organization, is a 403 with
// the reason — signing in again would change nothing, and the reason names the
// setting or claim that has to be fixed. Written as the endpoints write an
// error, so a client reads both the same way.
func refuse(w http.ResponseWriter, err error) {
	if !errors.Is(err, apierr.ErrForbidden) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	if err := json.NewEncoder(w).Encode(map[string]string{"error": redaction.RedactError(err)}); err != nil {
		// The status is sent; this only records that the reason was not.
		log.Debug().Err(err).Msg("Could not write the refusal to the caller")
	}
}

func (i *mandatoryHTTPAuthInterceptor) isPublicPath(path string) bool {
	if _, ok := i.publicPathSet[path]; ok {
		return true
	}
	for _, prefix := range publicPathPrefixes {
		// A bare prefix match is not enough: the path must go *beneath* it, so
		// that "/api/v1/hooks/" opening up does not also open "/api/v1/hooks"
		// itself or anything that merely starts with those characters.
		if strings.HasPrefix(path, prefix) && len(path) > len(prefix) {
			return true
		}
	}
	return false
}

func bearerTokenFromHeader(authHeader string) (string, bool) {
	prefix, token, found := strings.Cut(authHeader, " ")
	if !found || prefix != "Bearer" || token == "" || strings.ContainsAny(token, " \t") {
		return "", false
	}

	return token, true
}
