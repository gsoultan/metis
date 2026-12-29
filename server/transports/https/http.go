package https

import (
	"net/http"

	"github.com/gsoultan/metis/internal/pkg/envvar"

	"strings"

	"github.com/gsoultan/metis/server/interceptors/tenant"

	"github.com/gsoultan/metis/server/domains/observers/impl"
	"github.com/gsoultan/metis/server/domains/services"
	"github.com/gsoultan/metis/server/endpoints"
	"github.com/gsoultan/metis/server/interceptors"
	"github.com/gsoultan/metis/server/transports/connects"
	"github.com/gsoultan/metis/server/transports/https/approvals"
	"github.com/gsoultan/metis/server/transports/https/archives"
	"github.com/gsoultan/metis/server/transports/https/batchoperations"
	"github.com/gsoultan/metis/server/transports/https/collaboration"
	"github.com/gsoultan/metis/server/transports/https/common"
	"github.com/gsoultan/metis/server/transports/https/connectors"
	"github.com/gsoultan/metis/server/transports/https/decisions"
	"github.com/gsoultan/metis/server/transports/https/definitiondrafts"
	"github.com/gsoultan/metis/server/transports/https/definitions"
	"github.com/gsoultan/metis/server/transports/https/deviations"
	"github.com/gsoultan/metis/server/transports/https/environments"
	"github.com/gsoultan/metis/server/transports/https/external_tasks"
	"github.com/gsoultan/metis/server/transports/https/group"
	"github.com/gsoultan/metis/server/transports/https/inboxapps"
	"github.com/gsoultan/metis/server/transports/https/incidents"
	"github.com/gsoultan/metis/server/transports/https/machines"
	"github.com/gsoultan/metis/server/transports/https/notification"
	"github.com/gsoultan/metis/server/transports/https/operationlog"
	"github.com/gsoultan/metis/server/transports/https/organizationretention"
	"github.com/gsoultan/metis/server/transports/https/organizations"
	"github.com/gsoultan/metis/server/transports/https/outgoingwebhooks"
	"github.com/gsoultan/metis/server/transports/https/participants"
	"github.com/gsoultan/metis/server/transports/https/participantsources"
	"github.com/gsoultan/metis/server/transports/https/people"
	"github.com/gsoultan/metis/server/transports/https/platformteam"
	"github.com/gsoultan/metis/server/transports/https/platformusers"
	"github.com/gsoultan/metis/server/transports/https/processes"
	"github.com/gsoultan/metis/server/transports/https/projects"
	"github.com/gsoultan/metis/server/transports/https/releases"
	"github.com/gsoultan/metis/server/transports/https/retentionholds"
	"github.com/gsoultan/metis/server/transports/https/retentionperiods"
	"github.com/gsoultan/metis/server/transports/https/roles"
	"github.com/gsoultan/metis/server/transports/https/serverconnections"
	"github.com/gsoultan/metis/server/transports/https/serversettings"
	"github.com/gsoultan/metis/server/transports/https/setup"
	"github.com/gsoultan/metis/server/transports/https/simulationcases"
	"github.com/gsoultan/metis/server/transports/https/simulations"
	"github.com/gsoultan/metis/server/transports/https/tasks"
	"github.com/gsoultan/metis/server/transports/https/upgrades"
	"github.com/gsoultan/metis/server/transports/https/users"
	"github.com/gsoultan/metis/server/transports/https/webhookadmin"
	"github.com/gsoultan/metis/server/transports/https/webhooks"

	httptransport "github.com/go-kit/kit/transport/http"
)

func NewHTTPHandler(svc services.ServiceFacade, eps endpoints.Endpoints, sseObserver *impl.SSEObserver) http.Handler {
	m := http.NewServeMux()

	// Auth Middleware to extract user from token and put it in context
	f := interceptors.NewInterceptorFactory(svc, svc)
	authMiddleware := f.NewHTTPAuth(f.NewJWTStrategy())

	options := []httptransport.ServerOption{
		httptransport.ServerErrorEncoder(common.EncodeError),
	}

	// SSE Endpoint
	if sseObserver != nil {
		m.HandleFunc("GET "+EventStreamPath, eventStreamHandler(sseObserver,
			newEventStreamLimit(maxEventStreams, maxEventStreamsPerAccount)))
	}

	// Connect RPC
	path, handler := connects.NewConnectHandler(eps)
	m.Handle("/api/v1"+path, http.StripPrefix("/api/v1", handler))

	// Register Handlers
	setup.RegisterHandlers(m, eps.Setup, options)
	organizations.RegisterHandlers(m, eps.Organization, options)
	projects.RegisterHandlers(m, eps.Project, options)
	definitions.RegisterHandlers(m, eps.Definition, options)
	environments.RegisterHandlers(m, eps.Environment, options)
	participants.RegisterHandlers(m, eps.Participant, options)
	approvals.RegisterHandlers(m, eps.Approval, options)
	participantsources.RegisterHandlers(m, eps.ParticipantSource, options)
	people.RegisterHandlers(m, eps.People, options)
	platformusers.RegisterHandlers(m, eps.PlatformUser, options)
	processes.RegisterHandlers(m, eps.Process, options)
	tasks.RegisterHandlers(m, eps.Task, options)
	external_tasks.RegisterHandlers(m, eps.ExternalTask, options)
	users.RegisterHandlers(m, eps.User, options)
	group.RegisterHandlers(m, eps.Group, options)
	incidents.RegisterHandlers(m, eps.Incident, options)
	deviations.RegisterHandlers(m, eps.Deviation, options)
	retentionholds.RegisterHandlers(m, eps.RetentionHold, options)
	inboxapps.RegisterHandlers(m, eps.InboxApp, options)
	batchoperations.RegisterHandlers(m, eps.BatchOperation, options)
	operationlog.RegisterHandlers(m, eps.OperationLog, options)
	retentionperiods.RegisterHandlers(m, eps.RetentionPeriod, options)
	organizationretention.RegisterHandlers(m, eps.OrganizationRetention, options)
	archives.RegisterHandlers(m, eps.Archive, options)
	serversettings.RegisterHandlers(m, eps.ServerSetting, options)
	upgrades.RegisterHandlers(m, eps.Upgrade, options)
	serverconnections.RegisterHandlers(m, eps.ServerConnection, options)
	machines.RegisterHandlers(m, eps.Machine, options)
	platformteam.RegisterHandlers(m, eps.PlatformTeam, options)
	notification.RegisterHandlers(m, eps.Notification, options)
	decisions.RegisterHandlers(m, eps.Decision, options)
	connectors.RegisterHandlers(m, eps.Connector, options)
	collaboration.RegisterHandlers(m, eps.Collaboration, options)
	webhookadmin.RegisterHandlers(m, eps.Webhook, options)
	outgoingwebhooks.RegisterHandlers(m, eps.OutgoingWebhook, options)
	simulations.RegisterHandlers(m, eps.Simulation, options)
	simulationcases.RegisterHandlers(m, eps.SimulationCase, options)
	definitiondrafts.RegisterHandlers(m, eps.DefinitionDraft, options)
	releases.RegisterHandlers(m, eps.Release, options)
	roles.RegisterHandlers(m, eps.Role, options)

	// The public delivery endpoint. Registered straight onto the mux rather than
	// through an endpoint: the signature is over the exact bytes delivered, so
	// the body must not be decoded and re-encoded on the way to the verifier.
	webhooks.RegisterRoutes(m, svc)

	// The engine serves no pages; the web app is metis-server. Anything outside
	// the API is a 404 that says so.
	m.HandleFunc("/", notAnAPIPath)

	authenticatedHandler := authMiddleware.Wrap(m)
	return securityHeaders(withCORS(authenticatedHandler))
}

// envCORSOrigins configures cross-origin access as a comma-separated list of
// allowed origins, or "*" to allow any.
const envCORSOrigins = "METIS_CORS_ORIGINS"

// withCORS applies cross-origin headers.
//
// The default is no CORS at all. The web app is served by metis-server, which
// forwards the browser's API calls here from its own origin, and the Vite dev
// server proxies /api the same way, so neither case is cross-origin. The previous unconditional
// `Access-Control-Allow-Origin: *` therefore bought nothing and let any site
// on the internet call this API with a token it had obtained.
//
// Set METIS_CORS_ORIGINS when a separately hosted front end genuinely needs
// access.
func withCORS(next http.Handler) http.Handler {
	allowed := parseCORSOrigins(envvar.Get(envCORSOrigins))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := corsOrigin(allowed, r.Header.Get("Origin")); origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers",
				"Content-Type, Authorization, Idempotency-Key, "+tenant.OrganizationHeader)
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func parseCORSOrigins(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []string
	for _, o := range strings.Split(raw, ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}

// corsOrigin returns the value to echo back, or "" when the request origin is
// not allowed.
func corsOrigin(allowed []string, requestOrigin string) string {
	if len(allowed) == 0 || requestOrigin == "" {
		return ""
	}
	for _, a := range allowed {
		if a == "*" {
			return "*"
		}
		if a == requestOrigin {
			// Echo the specific origin rather than the list, so caches key
			// correctly (paired with Vary: Origin above).
			return requestOrigin
		}
	}
	return ""
}
