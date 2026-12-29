package repositories

import "github.com/gsoultan/metis/server/repositories/contracts"

// Repository defines the composite repository interface.
type Repository interface {
	Audit() contracts.AuditRepository

	// Deviation is what was done to an instance that its process did not decide;
	// written only inside the transaction that does it.
	Deviation() contracts.DeviationRepository

	// DeviationRequest is the requests waiting for a second administrator;
	// written only inside the change that asks, and decided once.
	DeviationRequest() contracts.DeviationRequestRepository

	// DeviationDecider decides a ledger row that waited for approval, once,
	// inside the change that decides its request.
	DeviationDecider() contracts.DeviationDecider

	// RetentionHold is the holds that keep instances out of the
	// finished-instance sweep; placed and released inside a transaction.
	RetentionHold() contracts.RetentionHoldRepository
	// RetentionPeriod is the periods processes are given, a row per change.
	RetentionPeriod() contracts.RetentionPeriodRepository
	// AuditArchive is the audit log's older months, sealed.
	AuditArchive() contracts.AuditArchiveRepository
	// OrganizationRetention is the periods organizations give each kind of
	// their data, a row per change.
	OrganizationRetention() contracts.OrganizationRetentionRepository
	// Archive is the finished instances the retention sweep moved out of the
	// live tables, read-only.
	Archive() contracts.ArchiveRepository
	// InstallationSetting is the server settings set from the Settings page,
	// a row per change.
	InstallationSetting() contracts.InstallationSettingRepository
	// ServerConnection is the servers releases are taken from and given to.
	ServerConnection() contracts.ServerConnectionRepository
	// Machine is the processes of this installation, as each last said it was.
	Machine() contracts.MachineRepository
	// PlatformTeam is the owner and super administrators who run the
	// installation above every organization.
	PlatformTeam() contracts.PlatformTeamRepository
	PlatformAssignment() contracts.PlatformAssignmentRepository
	PlatformOverview() contracts.PlatformOverviewRepository
	// SimulationCase is the simulation test cases each process keeps.
	SimulationCase() contracts.SimulationCaseRepository
	// DefinitionDraft is the processes being designed, saved before deploy.
	DefinitionDraft() contracts.DefinitionDraftRepository
	// Release is the releases a runtime holds: cut there, or imported into it.
	Release() contracts.ReleaseRepository
	// BatchOperation is the acts asked for on many instances at once, and
	// what came of each instance.
	BatchOperation() contracts.BatchOperationRepository

	// SharedCounter holds the counts that rate limits and circuit breakers
	// enforce across replicas rather than per process.
	SharedCounter() contracts.SharedCounterRepository

	// Broadcast is the SSE fan-out bus: it carries an event produced on one
	// replica to browsers connected to another.
	Broadcast() contracts.BroadcastRepository
	Connector() contracts.ConnectorRepository
	ConnectorInstance() contracts.ConnectorInstanceRepository
	Decision() contracts.DecisionRepository
	Definition() contracts.DefinitionRepository

	// Environment lists the runtimes a project deploys into. These rows live in
	// the main database; the data each environment holds is in the database it
	// names.
	Environment() contracts.EnvironmentRepository
	Deployment() contracts.DeploymentRepository
	ExternalTask() contracts.ExternalTaskRepository
	// ExternalTaskWorker is the workers that fetch them, as each fetch last
	// left them.
	ExternalTaskWorker() contracts.ExternalTaskWorkerRepository
	Form() contracts.FormRepository
	Incident() contracts.IncidentRepository
	Job() contracts.JobRepository
	Organization() contracts.OrganizationRepository
	Process() contracts.ProcessRepository

	// ServiceCall remembers a service task's outbound call across job attempts,
	// so a retry after a failed commit does not make it a second time.
	ServiceCall() contracts.ServiceCallRepository

	// Webhook stores the public addresses partners post events to, and the
	// deliveries already acted on.
	Webhook() contracts.WebhookRepository

	// OutgoingWebhook stores the addresses a project posts its events to, and
	// OutgoingWebhookQueue what each of them is owed.
	OutgoingWebhook() contracts.OutgoingWebhookRepository
	OutgoingWebhookQueue() contracts.OutgoingWebhookQueue

	// StartSchedule stores where each process's scheduled starts have got to.
	StartSchedule() contracts.StartScheduleRepository

	// ConnectorManifest stores connectors described by a document rather than
	// by Go.
	ConnectorManifest() contracts.ConnectorManifestRepository
	Project() contracts.ProjectRepository
	Subscription() contracts.SubscriptionRepository
	Task() contracts.TaskRepository
	User() contracts.UserRepository
	// UserSecondFactor keeps staff accounts' authenticator apps.
	UserSecondFactor() contracts.UserSecondFactorRepository
	Group() contracts.GroupRepository
	// PeopleDirectory reads the People directory as task work needs it: the
	// groups a pool task is matched against when a person acts, and who a
	// task names when a link is issued for it.
	PeopleDirectory() contracts.PeopleDirectoryRepository
	// TaskLink keeps the one-use links people act on tasks through.
	TaskLink() contracts.TaskLinkRepository
	Notification() contracts.NotificationRepository
	CompensatableActivity() contracts.CompensatableActivityRepository
	VariableSnapshot() contracts.VariableSnapshotRepository
	UnitOfWork() contracts.UnitOfWork
}
