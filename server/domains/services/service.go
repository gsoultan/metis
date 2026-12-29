package services

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/envvar"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/handlers/impl"
	observercontracts "github.com/gsoultan/metis/server/domains/observers/contracts"
	observerimpl "github.com/gsoultan/metis/server/domains/observers/impl"
	"github.com/gsoultan/metis/server/domains/services/contracts"
	serviceimpl "github.com/gsoultan/metis/server/domains/services/impl"
	"github.com/gsoultan/metis/server/repositories"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

type service struct {
	contracts.OrganizationService
	contracts.ProjectService
	contracts.DefinitionService
	contracts.EnvironmentService
	contracts.WorkflowUserService
	contracts.ParticipantSyncService
	contracts.PlatformUserService
	contracts.PeopleSignInService
	contracts.TaskService
	contracts.PeopleTaskService
	contracts.TaskLinkService
	contracts.PeopleSwitchOverService
	contracts.ApprovalLineService
	contracts.PersonAPIKeyService
	contracts.InboxAppService
	contracts.DeviceService
	contracts.PushSender
	contracts.ExecutionEngine
	contracts.JobService
	contracts.ExternalTaskService
	contracts.DecisionService
	contracts.MigrationService
	contracts.ConnectorService
	contracts.CollaborationService
	contracts.MessagingService
	contracts.WebhookService
	contracts.OutgoingWebhookService
	contracts.OutgoingWebhookDeliverer
	contracts.AdHocActivator
	contracts.UserService
	contracts.GroupService
	contracts.SetupService
	contracts.NotificationService
	contracts.SimulationService
	contracts.SimulationCaseService
	contracts.DefinitionDraftService
	contracts.ReleaseService
	contracts.DeviationService
	contracts.RetentionHoldService
	contracts.RetentionPeriodService
	contracts.OrganizationRetentionService
	contracts.ArchiveService
	contracts.InstallationSettingService
	contracts.ServerConnectionService
	contracts.MachineService
	contracts.PlatformTeamService
	contracts.PlatformOrganizationService
	contracts.PlatformAssignmentService
	contracts.UpgradeService
	contracts.BatchOperationService
	contracts.OperationLogService
	contracts.RuleImporter
}

type ServiceParams struct {
	OrganizationService    contracts.OrganizationService
	ProjectService         contracts.ProjectService
	DefinitionService      contracts.DefinitionService
	EnvironmentService     contracts.EnvironmentService
	WorkflowUserService    contracts.WorkflowUserService
	ParticipantSyncService contracts.ParticipantSyncService
	PlatformUserService    contracts.PlatformUserService
	PeopleSignInService    contracts.PeopleSignInService
	TaskService            contracts.TaskService
	PeopleTaskService      contracts.PeopleTaskService
	TaskLinkService        contracts.TaskLinkService
	PeopleSwitchOver       contracts.PeopleSwitchOverService
	// ApprovalLines defaults to approval lines run on the definitions, the
	// engine and the tasks above.
	ApprovalLines contracts.ApprovalLineService
	PersonAPIKeys contracts.PersonAPIKeyService
	// PersonDevices are the phones and browsers People registered for push.
	PersonDevices contracts.DeviceService
	// PushSender sends pushes to People's devices.
	PushSender            contracts.PushSender
	ExecutionEngine       contracts.ExecutionEngine
	JobService            contracts.JobService
	ExternalTaskService   contracts.ExternalTaskService
	DecisionService       contracts.DecisionService
	MigrationService      contracts.MigrationService
	ConnectorService      contracts.ConnectorService
	CollaborationService  contracts.CollaborationService
	MessagingService      contracts.MessagingService
	WebhookService        contracts.WebhookService
	OutgoingWebhooks      contracts.OutgoingWebhookService
	OutgoingDeliveries    contracts.OutgoingWebhookDeliverer
	AdHocActivator        contracts.AdHocActivator
	UserService           contracts.UserService
	GroupService          contracts.GroupService
	SetupService          contracts.SetupService
	NotificationService   contracts.NotificationService
	SimulationService     contracts.SimulationService
	SimulationCaseService contracts.SimulationCaseService
	// DefinitionDraftService keeps processes being designed, before deploy.
	DefinitionDraftService contracts.DefinitionDraftService
	// RuleImporter turns other rule engines' rules into decisions.
	RuleImporter           contracts.RuleImporter
	ReleaseService         contracts.ReleaseService
	DeviationService       contracts.DeviationService
	RetentionHoldService   contracts.RetentionHoldService
	RetentionPeriodService contracts.RetentionPeriodService
	// OrganizationRetention is how long each organization keeps its data.
	OrganizationRetention contracts.OrganizationRetentionService
	ArchiveService        contracts.ArchiveService
	// InstallationSettingService is the Settings page's server settings.
	InstallationSettingService contracts.InstallationSettingService
	// ServerConnections connects this server to the ones releases come from
	// and go to. Nil refuses every call.
	ServerConnections contracts.ServerConnectionService
	// Machines is the Servers page: the processes running this installation.
	// Nil refuses every call.
	Machines contracts.MachineService
	// PlatformTeam is the owner and super administrators who run the
	// installation. Nil refuses every call, and the platform gate then admits
	// only whom the operator names.
	PlatformTeam contracts.PlatformTeamService
	// PlatformOrganizations is every organization as the platform team runs
	// them. Nil refuses every call.
	PlatformOrganizations contracts.PlatformOrganizationService
	// PlatformAssignments lets the team into organizations. Nil refuses
	// every call.
	PlatformAssignments contracts.PlatformAssignmentService
	// UpgradeService is the Upgrades page. Nil refuses every call.
	UpgradeService        contracts.UpgradeService
	BatchOperationService contracts.BatchOperationService
	OperationLogService   contracts.OperationLogService
}

func NewService(p ServiceParams) ServiceFacade {
	// The facade embeds each service as an interface, and a call through one
	// that was not given is a nil dereference. The deviation service decides
	// who may loosen a rule: built without it, the facade answers every one
	// of its methods with a plain error that says so.
	if p.DeviationService == nil {
		p.DeviationService = serviceimpl.NewDeviationService(nil, nil, nil)
	}
	if p.RetentionHoldService == nil {
		p.RetentionHoldService = serviceimpl.NewUnavailableRetentionHoldService()
	}
	if p.RetentionPeriodService == nil {
		p.RetentionPeriodService = serviceimpl.NewUnavailableRetentionPeriodService()
	}
	if p.OrganizationRetention == nil {
		p.OrganizationRetention = serviceimpl.NewUnavailableOrganizationRetentionService()
	}
	if p.ArchiveService == nil {
		p.ArchiveService = serviceimpl.NewUnavailableArchiveService()
	}
	if p.InstallationSettingService == nil {
		p.InstallationSettingService = serviceimpl.NewUnavailableInstallationSettingService()
	}
	if p.UpgradeService == nil {
		p.UpgradeService = serviceimpl.NewUnavailableUpgradeService()
	}
	if p.ServerConnections == nil {
		p.ServerConnections = serviceimpl.NewUnavailableServerConnectionService()
	}
	if p.Machines == nil {
		p.Machines = serviceimpl.NewUnavailableMachineService()
	}
	if p.PlatformTeam == nil {
		p.PlatformTeam = serviceimpl.NewUnavailablePlatformTeamService()
	}
	if p.PlatformOrganizations == nil {
		p.PlatformOrganizations = serviceimpl.NewUnavailablePlatformTeamService()
	}
	if p.PlatformAssignments == nil {
		p.PlatformAssignments = serviceimpl.NewUnavailablePlatformTeamService()
	}
	if p.BatchOperationService == nil {
		p.BatchOperationService = serviceimpl.NewUnavailableBatchOperationService()
	}
	if p.OperationLogService == nil {
		p.OperationLogService = serviceimpl.NewUnavailableOperationLogService()
	}
	if p.PeopleTaskService == nil {
		p.PeopleTaskService = serviceimpl.NewUnavailablePeopleTaskService()
	}
	if p.TaskLinkService == nil {
		p.TaskLinkService = serviceimpl.NewUnavailableTaskLinkService()
	}
	if p.PersonAPIKeys == nil {
		p.PersonAPIKeys = serviceimpl.PersonAPIKeysOf(p.PeopleSignInService)
	}
	inboxApps := serviceimpl.InboxAppsOf(p.PeopleSignInService)
	if p.PeopleSwitchOver == nil {
		p.PeopleSwitchOver = serviceimpl.NewUnavailablePeopleSwitchOverService()
	}
	if p.PeopleSignInService == nil {
		p.PeopleSignInService = serviceimpl.NewUnavailablePeopleSignInService(
			"people cannot sign in: this server was wired without the People sign-in")
	}
	if p.PersonDevices == nil {
		p.PersonDevices = serviceimpl.NewUnavailablePersonDeviceService()
	}
	if p.PushSender == nil {
		p.PushSender = serviceimpl.NewUnavailablePushSender()
	}
	if p.ApprovalLines == nil {
		p.ApprovalLines = serviceimpl.NewApprovalLineService(p.DefinitionService, p.ExecutionEngine, p.TaskService, p.MigrationService)
	}
	if p.SimulationCaseService == nil {
		p.SimulationCaseService = serviceimpl.NewUnavailableSimulationCaseService()
	}
	if p.DefinitionDraftService == nil {
		p.DefinitionDraftService = serviceimpl.NewUnavailableDefinitionDraftService()
	}
	if p.ReleaseService == nil {
		p.ReleaseService = serviceimpl.NewUnavailableReleaseService()
	}
	if p.RuleImporter == nil {
		p.RuleImporter = serviceimpl.NewUnavailableRuleImporter()
	}
	return &service{
		OrganizationService:          p.OrganizationService,
		ProjectService:               p.ProjectService,
		DefinitionService:            p.DefinitionService,
		EnvironmentService:           p.EnvironmentService,
		WorkflowUserService:          p.WorkflowUserService,
		ParticipantSyncService:       p.ParticipantSyncService,
		PlatformUserService:          p.PlatformUserService,
		PeopleSignInService:          p.PeopleSignInService,
		TaskService:                  p.TaskService,
		PeopleTaskService:            p.PeopleTaskService,
		TaskLinkService:              p.TaskLinkService,
		PeopleSwitchOverService:      p.PeopleSwitchOver,
		ApprovalLineService:          p.ApprovalLines,
		PersonAPIKeyService:          p.PersonAPIKeys,
		InboxAppService:              inboxApps,
		DeviceService:                p.PersonDevices,
		PushSender:                   p.PushSender,
		ExecutionEngine:              p.ExecutionEngine,
		JobService:                   p.JobService,
		ExternalTaskService:          p.ExternalTaskService,
		DecisionService:              p.DecisionService,
		MigrationService:             p.MigrationService,
		ConnectorService:             p.ConnectorService,
		CollaborationService:         p.CollaborationService,
		MessagingService:             p.MessagingService,
		WebhookService:               p.WebhookService,
		OutgoingWebhookService:       p.OutgoingWebhooks,
		OutgoingWebhookDeliverer:     p.OutgoingDeliveries,
		AdHocActivator:               p.AdHocActivator,
		UserService:                  p.UserService,
		GroupService:                 p.GroupService,
		SetupService:                 p.SetupService,
		NotificationService:          p.NotificationService,
		SimulationService:            p.SimulationService,
		SimulationCaseService:        p.SimulationCaseService,
		DefinitionDraftService:       p.DefinitionDraftService,
		ReleaseService:               p.ReleaseService,
		DeviationService:             p.DeviationService,
		RetentionHoldService:         p.RetentionHoldService,
		RetentionPeriodService:       p.RetentionPeriodService,
		OrganizationRetentionService: p.OrganizationRetention,
		ArchiveService:               p.ArchiveService,
		InstallationSettingService:   p.InstallationSettingService,
		ServerConnectionService:      p.ServerConnections,
		MachineService:               p.Machines,
		PlatformTeamService:          p.PlatformTeam,
		PlatformOrganizationService:  p.PlatformOrganizations,
		PlatformAssignmentService:    p.PlatformAssignments,
		UpgradeService:               p.UpgradeService,
		BatchOperationService:        p.BatchOperationService,
		OperationLogService:          p.OperationLogService,
		RuleImporter:                 p.RuleImporter,
	}
}

// facadeSettings is what the services are built with beyond their
// collaborators: what whoever puts the server together read of its
// configuration and hands on. The services read no setting of this kind
// themselves.
type facadeSettings struct {
	// soleAdministratorOrganizations are the organizations whose only
	// administrator may approve a request they asked for themselves.
	soleAdministratorOrganizations []uuid.UUID

	// peopleSignIn signs People in. Nil leaves them unable to: see
	// WithPeopleSignIn.
	peopleSignIn contracts.PeopleSignInService

	// personDevices is where People's push devices are kept. Nil leaves
	// devices and push unavailable: see WithPersonDevices.
	personDevices repocontracts.PersonDeviceRepository

	// secondFactor is whether every staff password sign-in asks for a code.
	secondFactor serviceimpl.SecondFactorPolicy
	// credentials holds passwords and second factors for an embedding
	// program that took signing in over. Nil: the engine's own columns.
	credentials serviceimpl.Credentials

	// taskLinkLifetime is how long a task link is good for. Zero is
	// serviceimpl.DefaultTaskLinkLifetime: see WithTaskLinkLifetime.
	taskLinkLifetime time.Duration

	// upgrades is the Upgrades page. Nil refuses every call: see
	// WithUpgrades.
	upgrades contracts.UpgradeService

	// releaseKeys are the keys releases are signed and trusted by. Nil reads
	// them from the server's connections: see WithReleaseKeys.
	releaseKeys serviceimpl.ReleaseKeys
	// releasePolicy says which releases need another environment's live note
	// before they go live here. Nil lets the connections decide: see
	// WithReleasePolicy.
	releasePolicy serviceimpl.ReleasePolicy
	// serverIdentity is what this server is called and is for. Empty reads
	// them from METIS_SERVER_NAME and METIS_SERVER_PURPOSE.
	serverIdentity serviceimpl.ServerIdentitySource
	// machineSettings is what a machine added from the Servers page is
	// given. Nil, and no machine is accepted.
	machineSettings serviceimpl.MachineSettings
}

// FacadeOption changes what the services are built with.
type FacadeOption func(*facadeSettings)

// WithSoleAdministratorOrganizations names the organizations whose only
// administrator may approve a request they asked for themselves
// (serviceimpl.EnvSoleAdministratorOrganizations). Built without it, the
// services allow that in no organization, whatever the environment says:
// the server reads the list once, when it starts, announces it, and passes
// that same reading here.
func WithSoleAdministratorOrganizations(organizations []uuid.UUID) FacadeOption {
	return func(settings *facadeSettings) { settings.soleAdministratorOrganizations = organizations }
}

// WithPeopleSignIn is how People sign in. Built without it, nobody can sign in
// as a person: the server has no key to seal their tokens with, or no People
// directory to check them against, and refuses rather than guessing.
func WithPeopleSignIn(signIn contracts.PeopleSignInService) FacadeOption {
	return func(settings *facadeSettings) { settings.peopleSignIn = signIn }
}

// WithPersonDevices is where People's push devices are kept. Built without
// it, registering a device is refused with the reason: there is no People
// directory to keep them beside.
func WithPersonDevices(devices repocontracts.PersonDeviceRepository) FacadeOption {
	return func(settings *facadeSettings) { settings.personDevices = devices }
}

// WithTaskLinkLifetime is how long a task link is good for once issued. Built
// without it, a link lasts serviceimpl.DefaultTaskLinkLifetime.
func WithTaskLinkLifetime(lifetime time.Duration) FacadeOption {
	return func(settings *facadeSettings) { settings.taskLinkLifetime = lifetime }
}

// WithUpgrades is the Upgrades page's service. Built without it, the page is
// refused with the reason.
func WithUpgrades(upgrades contracts.UpgradeService) FacadeOption {
	return func(settings *facadeSettings) { settings.upgrades = upgrades }
}

// WithReleaseKeys is where the key this installation signs its releases with,
// and the keys whose releases it imports, are kept. Built without it, they are
// kept with the server's connections: a signing key made the first time one
// is needed, and the keys of the servers it accepted, with
// METIS_RELEASE_SIGNING_KEY and METIS_RELEASE_TRUSTED_KEYS still counting. A server
// that keeps them itself is answerable for who may change which keys are
// trusted.
func WithReleaseKeys(keys serviceimpl.ReleaseKeys) FacadeOption {
	return func(settings *facadeSettings) { settings.releaseKeys = keys }
}

// WithReleasePolicy is which releases go live here only with another
// environment's signed note that they went live there. Built without it, the
// server's connections decide: a production that accepted a staging before
// it requires staging's note.
func WithReleasePolicy(policy serviceimpl.ReleasePolicy) FacadeOption {
	return func(settings *facadeSettings) { settings.releasePolicy = policy }
}

// WithServerIdentity says what this server is called and is for, as the
// servers it connects to see it. Built without it, METIS_SERVER_NAME and
// METIS_SERVER_PURPOSE say.
func WithServerIdentity(identity serviceimpl.ServerIdentitySource) FacadeOption {
	return func(settings *facadeSettings) { settings.serverIdentity = identity }
}

// WithMachineSettings says what a machine added from the Servers page is
// given: this installation's config.yaml for the role it runs. Built without
// it, the page makes codes but accepts no machine.
func WithMachineSettings(machineSettings serviceimpl.MachineSettings) FacadeOption {
	return func(settings *facadeSettings) { settings.machineSettings = machineSettings }
}

// WithCredentials hands every account's password and second factor to the
// Identity of a program embedding the engine (engine.WithIdentity).
func WithCredentials(credentials serviceimpl.Credentials) FacadeOption {
	return func(settings *facadeSettings) { settings.credentials = credentials }
}

// WithSecondFactor is whether every staff password sign-in asks for a code
// from an authenticator app. Built without it, only accounts that set one up
// are asked: the server passes what serviceimpl.ReadSecondFactorPolicy reads,
// which is required unless a development stack says otherwise.
func WithSecondFactor(policy serviceimpl.SecondFactorPolicy) FacadeOption {
	return func(settings *facadeSettings) { settings.secondFactor = policy }
}

// NewServiceFacade creates and wires all sub-service implementations.
func NewServiceFacade(
	repo repositories.Repository,
	dispatcher observercontracts.EventDispatcher,
	sseObserver *observerimpl.SSEObserver,
	jwtSecret string,
	// participants is the storm-backed directory, nil on any engine but
	// PostgreSQL. Passed in rather than constructed here because the storm
	// connection belongs to the composition root, which is the only place that
	// knows whether there is one.
	participants contracts.WorkflowUserService,
	// sync is the directory registry, nil for the same reason participants can
	// be: it is built on the storm connection.
	sync contracts.ParticipantSyncService,
	// accounts manages platform administrators, nil for the same reason: it is
	// storm-backed.
	accounts contracts.PlatformUserService,
	options ...FacadeOption,
) ServiceFacade {
	if participants == nil {
		participants = serviceimpl.NewUnavailableWorkflowUserService()
	}
	if sync == nil {
		sync = serviceimpl.NewUnavailableParticipantSyncService()
	}
	if accounts == nil {
		accounts = serviceimpl.NewUnavailablePlatformUserService()
	}
	projectSvc := serviceimpl.NewProjectService(repo)
	defSvc := serviceimpl.NewDefinitionService(repo)
	environmentSvc := serviceimpl.NewEnvironmentService(repo)
	connectorSvc := serviceimpl.NewConnectorService(repo)
	feelEval := serviceimpl.NewFEELEvaluator()
	tableEval := serviceimpl.NewDecisionTableEvaluator(feelEval)
	collaborationSvc := serviceimpl.NewCollaborationService(sseObserver)

	// Create the engine with its non-circular mandatory dependencies.
	// NewExecutionEngine returns the concrete *Engine so the composition root
	// can call Apply() to inject circular collaborators after all are built.
	engine := serviceimpl.NewExecutionEngine(repo, dispatcher)
	varHistorySvc := serviceimpl.NewVariableHistoryService(repo.VariableSnapshot())

	auditWriter := serviceimpl.NewAuditWriter(repo.Audit())
	taskSvc := serviceimpl.NewTaskService(repo, engine, auditWriter,
		serviceimpl.WithTaskPeopleMatcher(participants), serviceimpl.WithTaskFormerNames(participants))
	externalTaskSvc := serviceimpl.NewExternalTaskService(repo, engine)
	decisionSvc := serviceimpl.NewDecisionService(repo, tableEval)
	var settings facadeSettings
	for _, option := range options {
		option(&settings)
	}
	// A suspension, or a team member's assignment, changes who may reach an
	// organization, so the user service forgets who it resolved; it is built
	// after this.
	var forgetPrincipals func()
	// The owner creates Global accounts as the user service creates any.
	var createAccount func(ctx context.Context, account entities.User, password string) error
	platformTeam := serviceimpl.NewPlatformTeamService(repo.PlatformTeam(), repo.Organization(), repo.UnitOfWork(),
		serviceimpl.WhenAccessChanges(func() {
			if forgetPrincipals != nil {
				forgetPrincipals()
			}
		}),
		serviceimpl.WithAssignments(repo.PlatformAssignment(), repo.User(), repo.Notification()),
		serviceimpl.WithAdministration(repo.User(), repo.Notification()),
		serviceimpl.WithOverview(repo.PlatformOverview(), repo.Machine()),
		serviceimpl.WithAccounts(func(ctx context.Context, account entities.User, password string) error {
			return createAccount(ctx, account, password)
		}, repo.User().Delete))
	userOptions := []serviceimpl.UserServiceOption{serviceimpl.WithSecondFactorPolicy(settings.secondFactor),
		serviceimpl.WithPlatformTeam(platformTeam)}
	var setupOptions []serviceimpl.SetupOption
	if settings.credentials != nil {
		userOptions = append(userOptions, serviceimpl.WithCredentials(settings.credentials))
		setupOptions = append(setupOptions, serviceimpl.WithSetupCredentials(settings.credentials))
	}
	userSvc := serviceimpl.NewUserService(repo, jwtSecret, userOptions...)
	forgetPrincipals = serviceimpl.PrincipalsForgetter(userSvc)
	createAccount = userSvc.CreateUser
	groupSvc := serviceimpl.NewGroupService(repo, serviceimpl.PrincipalForgetter(userSvc))
	orgSvc := serviceimpl.NewOrganizationService(repo, serviceimpl.PrincipalForgetter(userSvc))
	messagingSvc := serviceimpl.NewMessagingService(engine, externalTaskSvc)
	webhookSvc := serviceimpl.NewWebhookService(repo, engine)
	adHocActivator := serviceimpl.NewAdHocActivator(engine, repo)
	setupSvc := serviceimpl.NewSetupService(repo.User(), envvar.Get(serviceimpl.EnvSetupToken), setupOptions...)
	notificationSvc := serviceimpl.NewNotificationService(repo.Notification())

	// Resolve circular collaborators via functional options so the wiring is
	// grouped in one explicit call instead of scattered Set* method calls.
	//
	// NoOpLocker is a deliberate choice, not a placeholder. Job claiming is made
	// exactly-once by the conditional row update in jobRepository.Lock, which
	// holds on every supported dialect; a distributed lock on top would add a
	// round trip per job to the poll loop and decide nothing the row update has
	// not already decided. serviceimpl.PostgresLocker exists for work that has
	// no such row to arbitrate it — a single-owner background consumer — and is
	// the intended mechanism there. See docs/recovery.md §2.1.
	jobSvc := serviceimpl.NewJobService(repo, engine, connectorSvc, serviceimpl.NewNoOpLocker(), impl.NewErrorBoundaryMatcher(),
		serviceimpl.WithNextRuleOfferer(taskSvc))
	handlerFactory := impl.NewNodeHandlerFactory(engine, taskSvc, jobSvc, externalTaskSvc, decisionSvc, repo.Subscription(), auditWriter,
		impl.WithPeopleMatcher(participants))
	// After the engine, because a migration that skips a node advances the
	// instance through the engine rather than reimplementing the advance.
	migrationSvc := serviceimpl.NewMigrationService(repo, engine)

	engine.Apply(
		serviceimpl.WithVariableHistoryService(varHistorySvc),
		serviceimpl.WithJobService(jobSvc),
		serviceimpl.WithHandlerFactory(handlerFactory),
		// Who started a run is read from People: their teams and fields,
		// kept on the run as its starter.
		serviceimpl.WithStarterDirectory(participants),
	)
	// Deleting a definition drops the engine's decoded copy of it. Wired here
	// because this is the only place holding both, and a cache that outlives
	// its source keeps running something an administrator removed.
	defSvc.InvalidateWith(engine.ForgetDefinitions)
	// A deploy checks the steps offered to people who match against the
	// project's person fields.
	defSvc.CheckPeopleMatchesWith(participants.ListPersonFields)

	// Simulation gets a *fresh* engine per run, built from the same parts as the
	// real one so it cannot quietly differ from it, but with two of them
	// swapped: its own dispatcher, so nothing fans out to browsers, webhooks or
	// notifications, and its own job service, so no connector is ever called and
	// no timer ever sleeps. The run itself is rolled back; see simulation.go.
	simulationSvc := serviceimpl.NewSimulationService(repo, func(
		dispatcher observercontracts.EventDispatcher,
		jobs contracts.JobService,
	) contracts.ExecutionEngine {
		simEngine := serviceimpl.NewExecutionEngine(repo, dispatcher)
		simTaskSvc := serviceimpl.NewTaskService(repo, simEngine, auditWriter)
		simExternalTaskSvc := serviceimpl.NewExternalTaskService(repo, simEngine)
		simEngine.Apply(
			serviceimpl.WithJobService(jobs),
			serviceimpl.WithHandlerFactory(impl.NewNodeHandlerFactory(
				simEngine, simTaskSvc, jobs, simExternalTaskSvc,
				decisionSvc, repo.Subscription(), auditWriter,
				impl.WithPeopleMatcher(participants),
			)),
		)
		return simEngine
	})

	// The release keys and policy are the server's connections unless the
	// program embedding the engine keeps its own.
	connectionKeys := serviceimpl.NewConnectionReleaseKeys(repo.ServerConnection())
	releaseKeys, releasePolicy := settings.releaseKeys, settings.releasePolicy
	if releaseKeys == nil {
		releaseKeys = connectionKeys
	}
	if releasePolicy == nil {
		releasePolicy = connectionKeys
	}

	releaseSvc := serviceimpl.NewReleaseService(repo, defSvc, decisionSvc, connectorSvc,
		serviceimpl.ReleaseParts{Simulation: simulationSvc, Protected: environmentSvc.RuntimeProtected, Keys: releaseKeys, Policy: releasePolicy})

	deviationLedger := serviceimpl.NewDeviationLedger(repo)
	instanceDeviator := serviceimpl.NewInstanceDeviationService(repo, engine)
	return NewService(ServiceParams{
		OrganizationService:    orgSvc,
		ProjectService:         projectSvc,
		DefinitionService:      defSvc,
		EnvironmentService:     environmentSvc,
		WorkflowUserService:    participants,
		ParticipantSyncService: sync,
		PlatformUserService:    accounts,
		PeopleSignInService:    settings.peopleSignIn,
		PersonDevices:          personDevicesOf(settings.personDevices),
		PushSender:             pushSenderOf(connectorSvc, settings.personDevices),
		TaskService:            taskSvc,
		PeopleTaskService:      serviceimpl.PeopleTasksOf(taskSvc),
		TaskLinkService:        serviceimpl.TaskLinksOf(taskSvc, settings.taskLinkLifetime),
		PeopleSwitchOver:       serviceimpl.PeopleSwitchOverOf(repo, participants, taskSvc),
		ExecutionEngine:        engine,
		JobService:             jobSvc,
		ExternalTaskService:    externalTaskSvc,
		DecisionService:        decisionSvc,
		RuleImporter:           serviceimpl.NewRuleImportService(repo, decisionSvc, defSvc),
		MigrationService:       migrationSvc,
		ConnectorService:       connectorSvc,
		CollaborationService:   collaborationSvc,
		MessagingService:       messagingSvc,
		WebhookService:         webhookSvc,
		OutgoingWebhooks: serviceimpl.NewOutgoingWebhookService(repo.OutgoingWebhook(),
			serviceimpl.ResolveOutgoingWebhookSettings()),
		OutgoingDeliveries: serviceimpl.NewOutgoingWebhookDeliverer(repo.OutgoingWebhookQueue(),
			serviceimpl.ResolveOutgoingWebhookSettings()),
		AdHocActivator:         adHocActivator,
		UserService:            userSvc,
		GroupService:           groupSvc,
		SetupService:           setupSvc,
		NotificationService:    notificationSvc,
		SimulationService:      simulationSvc,
		SimulationCaseService:  serviceimpl.NewSimulationCaseService(repo),
		DefinitionDraftService: serviceimpl.NewDefinitionDraftService(repo),
		ReleaseService:         releaseSvc,
		DeviationService: serviceimpl.NewDeviationService(deviationLedger,
			instanceDeviator,
			serviceimpl.NewDeviationRequestService(repo, engine,
				serviceimpl.WithSoleAdministratorOrganizations(settings.soleAdministratorOrganizations))),
		RetentionHoldService:       serviceimpl.NewRetentionHoldService(repo, auditWriter),
		RetentionPeriodService:     serviceimpl.NewRetentionPeriodService(repo),
		OrganizationRetention:      serviceimpl.NewOrganizationRetentionService(repo),
		ArchiveService:             serviceimpl.NewArchiveService(repo),
		InstallationSettingService: serviceimpl.NewInstallationSettingService(repo.InstallationSetting()),
		ServerConnections: serviceimpl.NewServerConnectionService(repo.ServerConnection(), releaseKeys, settings.serverIdentity,
			serviceimpl.ReleaseDeliveryParts{Releases: releaseSvc, Projects: repo.Project(), Organizations: repo.Organization()}),
		Machines:              serviceimpl.NewMachineService(repo.Machine(), settings.machineSettings),
		PlatformTeam:          platformTeam,
		PlatformOrganizations: platformTeam,
		PlatformAssignments:   platformTeam,
		UpgradeService:        settings.upgrades,
		BatchOperationService: serviceimpl.NewBatchOperationService(repo, instanceDeviator, jobSvc,
			serviceimpl.AccountLoader(userSvc), serviceimpl.DefaultBatchOperationSettings()),
		OperationLogService: serviceimpl.NewOperationLogService(repo),
	})
}

// Ensure service implements ServiceFacade
var _ ServiceFacade = (*service)(nil)

// personDevicesOf is the device service over devices, or nil without them.
func personDevicesOf(devices repocontracts.PersonDeviceRepository) contracts.DeviceService {
	if devices == nil {
		return nil
	}
	return serviceimpl.NewPersonDeviceService(devices)
}

// pushSenderOf is the push sender over devices, or nil without them.
func pushSenderOf(connectors contracts.ConnectorService, devices repocontracts.PersonDeviceRepository) contracts.PushSender {
	if devices == nil {
		return nil
	}
	return serviceimpl.NewPushSender(connectors, devices, nil)
}
