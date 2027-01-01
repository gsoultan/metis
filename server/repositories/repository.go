package repositories

import (
	"github.com/gsoultan/metis/server/repositories/contracts"
	stormdb "github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/pg"
)

type repository struct {
	audit                 contracts.AuditRepository
	deviation             contracts.DeviationRepository
	deviationRequest      contracts.DeviationRequestRepository
	deviationDecider      contracts.DeviationDecider
	retentionHold         contracts.RetentionHoldRepository
	retentionPeriod       contracts.RetentionPeriodRepository
	orgRetention          contracts.OrganizationRetentionRepository
	auditArchive          contracts.AuditArchiveRepository
	archive               contracts.ArchiveRepository
	installationSetting   contracts.InstallationSettingRepository
	serverConnection      contracts.ServerConnectionRepository
	machine               contracts.MachineRepository
	platformTeam          contracts.PlatformTeamRepository
	platformAssignment    contracts.PlatformAssignmentRepository
	platformOverview      contracts.PlatformOverviewRepository
	simulationCase        contracts.SimulationCaseRepository
	definitionDraft       contracts.DefinitionDraftRepository
	release               contracts.ReleaseRepository
	batchOperation        contracts.BatchOperationRepository
	broadcast             contracts.BroadcastRepository
	sharedCounter         contracts.SharedCounterRepository
	connector             contracts.ConnectorRepository
	connectorInstance     contracts.ConnectorInstanceRepository
	decision              contracts.DecisionRepository
	definition            contracts.DefinitionRepository
	environment           contracts.EnvironmentRepository
	deployment            contracts.DeploymentRepository
	externalTask          contracts.ExternalTaskRepository
	externalTaskWorker    contracts.ExternalTaskWorkerRepository
	form                  contracts.FormRepository
	incident              contracts.IncidentRepository
	job                   contracts.JobRepository
	organization          contracts.OrganizationRepository
	process               contracts.ProcessRepository
	serviceCall           contracts.ServiceCallRepository
	webhook               contracts.WebhookRepository
	outgoingWebhook       contracts.OutgoingWebhookRepository
	outgoingWebhookQueue  contracts.OutgoingWebhookQueue
	startSchedule         contracts.StartScheduleRepository
	connectorManifest     contracts.ConnectorManifestRepository
	project               contracts.ProjectRepository
	subscription          contracts.SubscriptionRepository
	task                  contracts.TaskRepository
	user                  contracts.UserRepository
	userSecondFactor      contracts.UserSecondFactorRepository
	group                 contracts.GroupRepository
	peopleDirectory       contracts.PeopleDirectoryRepository
	taskLink              contracts.TaskLinkRepository
	notification          contracts.NotificationRepository
	compensatableActivity contracts.CompensatableActivityRepository
	variableSnapshot      contracts.VariableSnapshotRepository
	uow                   contracts.UnitOfWork
}

// NewRepository creates a new composite repository.
//
// Two connections while the port is under way: the GORM one for the
// repositories that have not moved and the storm one for those that have. They
// are the same database — the composition root resolves the DSN once — which is
// what lets a repository move without the services calling it changing.
//
// A nil storm connection means the ported repositories are unavailable, which
// is a programming error rather than a configuration one now that PostgreSQL is
// the only engine. It panics rather than falling back to GORM: a fallback would
// mean the tests exercise one implementation and production the other.
func NewRepository(conn *stormdb.Conn) Repository {
	if conn == nil {
		panic("repositories: a storm connection is required; the ported repositories have no GORM implementation left")
	}
	return &repository{
		audit:                 pg.NewAuditRepository(conn),
		deviation:             pg.NewDeviationRepository(conn),
		deviationRequest:      pg.NewDeviationRequestRepository(conn),
		deviationDecider:      pg.NewDeviationDecider(conn),
		retentionHold:         pg.NewRetentionHoldRepository(conn),
		retentionPeriod:       pg.NewRetentionPeriodRepository(conn),
		orgRetention:          pg.NewOrganizationRetentionRepository(conn),
		auditArchive:          pg.NewAuditArchiveRepository(conn),
		archive:               pg.NewArchiveRepository(conn),
		installationSetting:   pg.NewInstallationSettingRepository(conn),
		serverConnection:      pg.NewServerConnectionRepository(conn),
		machine:               pg.NewMachineRepository(conn),
		platformTeam:          pg.NewPlatformTeamRepository(conn),
		platformAssignment:    pg.NewPlatformAssignmentRepository(conn),
		platformOverview:      pg.NewPlatformOverviewRepository(conn),
		simulationCase:        pg.NewSimulationCaseRepository(conn),
		definitionDraft:       pg.NewDefinitionDraftRepository(conn),
		release:               pg.NewReleaseRepository(conn),
		batchOperation:        pg.NewBatchOperationRepository(conn),
		broadcast:             pg.NewBroadcastRepository(conn),
		sharedCounter:         pg.NewSharedCounterRepository(conn),
		connector:             pg.NewConnectorRepository(conn),
		connectorInstance:     pg.NewConnectorInstanceRepository(conn),
		decision:              pg.NewDecisionRepository(conn),
		definition:            pg.NewDefinitionRepository(conn),
		environment:           pg.NewEnvironmentRepository(conn),
		deployment:            pg.NewDeploymentRepository(conn),
		externalTask:          pg.NewExternalTaskRepository(conn),
		externalTaskWorker:    pg.NewExternalTaskWorkerRepository(conn),
		form:                  pg.NewFormRepository(conn),
		incident:              pg.NewIncidentRepository(conn),
		job:                   pg.NewJobRepository(conn),
		organization:          pg.NewOrganizationRepository(conn),
		process:               pg.NewProcessRepository(conn),
		serviceCall:           pg.NewServiceCallRepository(conn),
		webhook:               pg.NewWebhookRepository(conn),
		outgoingWebhook:       pg.NewOutgoingWebhookRepository(conn),
		outgoingWebhookQueue:  pg.NewOutgoingWebhookQueue(conn),
		startSchedule:         pg.NewStartScheduleRepository(conn),
		connectorManifest:     pg.NewConnectorManifestRepository(conn),
		project:               pg.NewProjectRepository(conn),
		subscription:          pg.NewSubscriptionRepository(conn),
		task:                  pg.NewTaskRepository(conn),
		user:                  pg.NewUserRepository(conn),
		userSecondFactor:      pg.NewUserSecondFactorRepository(conn),
		group:                 pg.NewGroupRepository(conn),
		peopleDirectory:       pg.NewPeopleDirectoryRepository(conn),
		taskLink:              pg.NewTaskLinkRepository(conn),
		notification:          pg.NewNotificationRepository(conn),
		compensatableActivity: pg.NewCompensatableActivityRepository(conn),
		variableSnapshot:      pg.NewVariableSnapshotRepository(conn),
		uow:                   newUnitOfWork(conn),
	}
}

func (r *repository) Audit() contracts.AuditRepository         { return r.audit }
func (r *repository) Deviation() contracts.DeviationRepository { return r.deviation }
func (r *repository) DeviationRequest() contracts.DeviationRequestRepository {
	return r.deviationRequest
}
func (r *repository) DeviationDecider() contracts.DeviationDecider { return r.deviationDecider }
func (r *repository) RetentionHold() contracts.RetentionHoldRepository {
	return r.retentionHold
}
func (r *repository) RetentionPeriod() contracts.RetentionPeriodRepository {
	return r.retentionPeriod
}

func (r *repository) AuditArchive() contracts.AuditArchiveRepository {
	return r.auditArchive
}

func (r *repository) OrganizationRetention() contracts.OrganizationRetentionRepository {
	return r.orgRetention
}
func (r *repository) Archive() contracts.ArchiveRepository { return r.archive }

func (r *repository) InstallationSetting() contracts.InstallationSettingRepository {
	return r.installationSetting
}

func (r *repository) ServerConnection() contracts.ServerConnectionRepository {
	return r.serverConnection
}
func (r *repository) Machine() contracts.MachineRepository { return r.machine }
func (r *repository) PlatformTeam() contracts.PlatformTeamRepository {
	return r.platformTeam
}
func (r *repository) PlatformOverview() contracts.PlatformOverviewRepository {
	return r.platformOverview
}

func (r *repository) PlatformAssignment() contracts.PlatformAssignmentRepository {
	return r.platformAssignment
}
func (r *repository) BatchOperation() contracts.BatchOperationRepository {
	return r.batchOperation
}
func (r *repository) SimulationCase() contracts.SimulationCaseRepository {
	return r.simulationCase
}

func (r *repository) DefinitionDraft() contracts.DefinitionDraftRepository {
	return r.definitionDraft
}

func (r *repository) Release() contracts.ReleaseRepository {
	return r.release
}
func (r *repository) Broadcast() contracts.BroadcastRepository { return r.broadcast }
func (r *repository) SharedCounter() contracts.SharedCounterRepository {
	return r.sharedCounter
}
func (r *repository) Connector() contracts.ConnectorRepository { return r.connector }
func (r *repository) ConnectorInstance() contracts.ConnectorInstanceRepository {
	return r.connectorInstance
}
func (r *repository) Decision() contracts.DecisionRepository         { return r.decision }
func (r *repository) Definition() contracts.DefinitionRepository     { return r.definition }
func (r *repository) Environment() contracts.EnvironmentRepository   { return r.environment }
func (r *repository) Deployment() contracts.DeploymentRepository     { return r.deployment }
func (r *repository) ExternalTask() contracts.ExternalTaskRepository { return r.externalTask }
func (r *repository) ExternalTaskWorker() contracts.ExternalTaskWorkerRepository {
	return r.externalTaskWorker
}
func (r *repository) Form() contracts.FormRepository                 { return r.form }
func (r *repository) Incident() contracts.IncidentRepository         { return r.incident }
func (r *repository) Job() contracts.JobRepository                   { return r.job }
func (r *repository) Organization() contracts.OrganizationRepository { return r.organization }
func (r *repository) Process() contracts.ProcessRepository           { return r.process }
func (r *repository) ServiceCall() contracts.ServiceCallRepository   { return r.serviceCall }
func (r *repository) Webhook() contracts.WebhookRepository           { return r.webhook }
func (r *repository) OutgoingWebhook() contracts.OutgoingWebhookRepository {
	return r.outgoingWebhook
}
func (r *repository) OutgoingWebhookQueue() contracts.OutgoingWebhookQueue {
	return r.outgoingWebhookQueue
}
func (r *repository) StartSchedule() contracts.StartScheduleRepository {
	return r.startSchedule
}
func (r *repository) ConnectorManifest() contracts.ConnectorManifestRepository {
	return r.connectorManifest
}
func (r *repository) Project() contracts.ProjectRepository           { return r.project }
func (r *repository) Subscription() contracts.SubscriptionRepository { return r.subscription }
func (r *repository) Task() contracts.TaskRepository                 { return r.task }
func (r *repository) User() contracts.UserRepository                 { return r.user }

// UserSecondFactor keeps staff accounts' authenticator apps.
func (r *repository) UserSecondFactor() contracts.UserSecondFactorRepository {
	return r.userSecondFactor
}
func (r *repository) Group() contracts.GroupRepository { return r.group }
func (r *repository) PeopleDirectory() contracts.PeopleDirectoryRepository {
	return r.peopleDirectory
}

func (r *repository) TaskLink() contracts.TaskLinkRepository {
	return r.taskLink
}
func (r *repository) Notification() contracts.NotificationRepository { return r.notification }
func (r *repository) CompensatableActivity() contracts.CompensatableActivityRepository {
	return r.compensatableActivity
}
func (r *repository) VariableSnapshot() contracts.VariableSnapshotRepository {
	return r.variableSnapshot
}
func (r *repository) UnitOfWork() contracts.UnitOfWork { return r.uow }
