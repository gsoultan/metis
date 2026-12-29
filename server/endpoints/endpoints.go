package endpoints

import (
	"github.com/go-kit/kit/endpoint"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services"
	"github.com/gsoultan/metis/server/endpoints/approval"
	"github.com/gsoultan/metis/server/endpoints/archive"
	"github.com/gsoultan/metis/server/endpoints/batchoperation"
	"github.com/gsoultan/metis/server/endpoints/collaboration"
	"github.com/gsoultan/metis/server/endpoints/connector"
	"github.com/gsoultan/metis/server/endpoints/decision"
	"github.com/gsoultan/metis/server/endpoints/definition"
	"github.com/gsoultan/metis/server/endpoints/definitiondraft"
	"github.com/gsoultan/metis/server/endpoints/deviation"
	"github.com/gsoultan/metis/server/endpoints/environment"
	"github.com/gsoultan/metis/server/endpoints/external_task"
	"github.com/gsoultan/metis/server/endpoints/group"
	"github.com/gsoultan/metis/server/endpoints/inboxapp"
	"github.com/gsoultan/metis/server/endpoints/incident"
	"github.com/gsoultan/metis/server/endpoints/machine"
	"github.com/gsoultan/metis/server/endpoints/notification"
	"github.com/gsoultan/metis/server/endpoints/operationlog"
	"github.com/gsoultan/metis/server/endpoints/organization"
	"github.com/gsoultan/metis/server/endpoints/organizationretention"
	"github.com/gsoultan/metis/server/endpoints/outgoingwebhook"
	"github.com/gsoultan/metis/server/endpoints/participant"
	"github.com/gsoultan/metis/server/endpoints/participantsource"
	"github.com/gsoultan/metis/server/endpoints/people"
	"github.com/gsoultan/metis/server/endpoints/platformteam"
	"github.com/gsoultan/metis/server/endpoints/platformuser"
	"github.com/gsoultan/metis/server/endpoints/process"
	"github.com/gsoultan/metis/server/endpoints/project"
	"github.com/gsoultan/metis/server/endpoints/release"
	"github.com/gsoultan/metis/server/endpoints/retentionhold"
	"github.com/gsoultan/metis/server/endpoints/retentionperiod"
	"github.com/gsoultan/metis/server/endpoints/role"
	"github.com/gsoultan/metis/server/endpoints/serverconnection"
	"github.com/gsoultan/metis/server/endpoints/serversetting"
	"github.com/gsoultan/metis/server/endpoints/setup"
	"github.com/gsoultan/metis/server/endpoints/simulation"
	"github.com/gsoultan/metis/server/endpoints/simulationcase"
	"github.com/gsoultan/metis/server/endpoints/task"
	"github.com/gsoultan/metis/server/endpoints/upgrade"
	"github.com/gsoultan/metis/server/endpoints/user"
	"github.com/gsoultan/metis/server/endpoints/webhook"
	"github.com/gsoultan/metis/server/interceptors"
)

type Endpoints struct {
	Collaboration     collaboration.Endpoints
	Connector         connector.Endpoints
	Decision          decision.Endpoints
	Webhook           webhook.Endpoints
	OutgoingWebhook   outgoingwebhook.Endpoints
	Definition        definition.Endpoints
	Environment       environment.Endpoints
	Participant       participant.Endpoints
	Approval          approval.Endpoints
	ParticipantSource participantsource.Endpoints
	People            people.Endpoints
	PlatformUser      platformuser.Endpoints
	ExternalTask      external_task.Endpoints
	Incident          incident.Endpoints
	Deviation         deviation.Endpoints
	RetentionHold     retentionhold.Endpoints
	InboxApp          inboxapp.Endpoints
	BatchOperation    batchoperation.Endpoints
	OperationLog      operationlog.Endpoints
	RetentionPeriod   retentionperiod.Endpoints
	// OrganizationRetention is how long an organization keeps its data.
	OrganizationRetention organizationretention.Endpoints
	Archive               archive.Endpoints
	ServerSetting         serversetting.Endpoints
	Upgrade               upgrade.Endpoints
	ServerConnection      serverconnection.Endpoints
	Machine               machine.Endpoints
	PlatformTeam          platformteam.Endpoints
	Organization          organization.Endpoints
	Process               process.Endpoints
	Project               project.Endpoints
	Setup                 setup.Endpoints
	Task                  task.Endpoints
	User                  user.Endpoints
	Group                 group.Endpoints
	Notification          notification.Endpoints
	Simulation            simulation.Endpoints
	SimulationCase        simulationcase.Endpoints
	DefinitionDraft       definitiondraft.Endpoints
	Release               release.Endpoints
	Role                  role.Endpoints
}

// Failer is an interface that should be implemented by response types that can fail.
type Failer interface {
	Failed() error
}

func MakeEndpoints(s services.ServiceFacade) Endpoints {
	f := interceptors.NewInterceptorFactory(s, s)
	if s != nil {
		f.UseRuntimeProtection(s.RuntimeProtected)
	}
	// protected proves only that the caller is signed in. The chains below it
	// additionally prove *who* they are.
	//
	// Everything not listed here stays on `protected` deliberately: task
	// inbox actions, reading instances and starting a process are the daily
	// work of an ordinary participant, and requiring a role for them would
	// break the primary flow rather than secure it. The role gates sit on the
	// endpoints where a compromised ordinary account would otherwise be able
	// to escalate — managing identities and tenancy, authoring code the engine
	// executes, and changing the fate of running work.
	protected := f.ProtectedChain
	adminOnly := func(method string) func(endpoint.Endpoint) endpoint.Endpoint {
		return f.ProtectedChainWithRoles(method, entities.RoleAdmin)
	}
	designer := func(method string) func(endpoint.Endpoint) endpoint.Endpoint {
		return f.ProtectedChainWithRoles(method, entities.RoleAdmin, entities.RoleDesigner)
	}
	// modelChange is for what changes the models a runtime runs. Outside a
	// protected runtime it admits whom designer admits; in a protected one
	// (production) a releaser or an administrator, and no designer, so the
	// models people rely on change only as a release.
	modelChange := func(method string) func(endpoint.Endpoint) endpoint.Endpoint {
		return f.ModelChangeChain(method, entities.RoleAdmin, entities.RoleDesigner, entities.RoleReleaser)
	}
	operator := func(method string) func(endpoint.Endpoint) endpoint.Endpoint {
		return f.ProtectedChainWithRoles(method, entities.RoleAdmin, entities.RoleOperator)
	}
	// The chains above count the roles an account holds in every organization
	// and the ones it holds in the organization the request is for. globalAdmin
	// counts only the first: it is for what no one organization owns, which an
	// administrator of one organization must not reach through a role granted
	// there. It admits exactly the administrators it admitted before roles
	// could be granted in one organization.
	globalAdmin := func(method string) func(endpoint.Endpoint) endpoint.Endpoint {
		return f.ProtectedChainWithGlobalRoles(method, entities.RoleAdmin)
	}
	// platformAdmin is for what every organization on the installation shares.
	// It admits the platform team — the owner and the super administrators —
	// and the accounts the operator names in METIS_PLATFORM_ADMINS, whatever
	// roles they hold, from Global: no organization is needed or resolved.
	platformAdmin := f.PlatformChain
	// signedIn is for what anybody signed in may read or ask about
	// themselves: no organization is resolved, and no role is read.
	signedIn := f.SignedInChain
	public := f.PublicChain
	// person is for People routes: a signed-in person, and nobody else.
	person := f.PersonChain

	collaborationEndpoints := collaboration.MakeEndpoints(s)
	collaborationEndpoints.BroadcastCollaboration = protected("BroadcastCollaboration")(collaborationEndpoints.BroadcastCollaboration)

	connectorEndpoints := connector.MakeEndpoints(s)
	connectorEndpoints.ListConnectors = protected("ListConnectors")(connectorEndpoints.ListConnectors)
	connectorEndpoints.ListConnectorInstances = protected("ListConnectorInstances")(connectorEndpoints.ListConnectorInstances)
	connectorEndpoints.CreateConnectorInstance = adminOnly("CreateConnectorInstance")(connectorEndpoints.CreateConnectorInstance)
	connectorEndpoints.UpdateConnectorInstance = adminOnly("UpdateConnectorInstance")(connectorEndpoints.UpdateConnectorInstance)
	connectorEndpoints.DeleteConnectorInstance = adminOnly("DeleteConnectorInstance")(connectorEndpoints.DeleteConnectorInstance)
	// Administrators only. It runs a connector with a configuration the caller
	// writes — any host, any port — and the SMTP and AMQP connectors dial it
	// directly, with no egress guard. Behind a login alone, every signed-in
	// account could make the server connect wherever it liked, and read from the
	// error whether something was listening there. The Connectors page's
	// connection test is its only working caller, and that page is theirs; an
	// administrator can already point a saved connection anywhere.
	connectorEndpoints.ExecuteConnector = adminOnly("ExecuteConnector")(connectorEndpoints.ExecuteConnector)
	// Designers write the steps, and the connection a step is tried against is
	// the project's saved one — never the caller's to choose, which is what
	// lets this be theirs where ExecuteConnector cannot be.
	connectorEndpoints.TryConnectorStep = designer("TryConnectorStep")(connectorEndpoints.TryConnectorStep)

	// The connector *templates*, as opposed to the instances above. These three
	// were routed and never wrapped, so any authenticated account could add,
	// rewrite or delete one — while creating an instance of the same connector
	// needed an administrator. A connector describes what the engine calls out
	// to and with which credentials, which is the definition of "authoring code
	// the engine executes". And a template has no organization: its key is
	// unique across the installation, and every organization's connections are
	// configured through its schema, which is what marks a setting as a
	// password. So, like the manifests below, it is the platform's to change.
	connectorEndpoints.CreateConnector = platformAdmin("CreateConnector")(connectorEndpoints.CreateConnector)
	connectorEndpoints.UpdateConnector = platformAdmin("UpdateConnector")(connectorEndpoints.UpdateConnector)
	connectorEndpoints.DeleteConnector = platformAdmin("DeleteConnector")(connectorEndpoints.DeleteConnector)

	// Installing a connector adds an address this engine will call with the
	// tenant's credentials attached — every tenant's: a manifest is
	// installation-wide, and a step in any organization that names its key runs
	// it. So installing, switching and removing one is the platform's decision
	// rather than one organization's administrator's. Reading the catalogue is
	// neither: it is every organization's alike, so anybody signed in reads
	// it, the platform team from Global, in no organization, too.
	connectorEndpoints.InstallManifest = platformAdmin("InstallConnectorManifest")(connectorEndpoints.InstallManifest)
	connectorEndpoints.SetManifestEnabled = platformAdmin("SetConnectorManifestEnabled")(connectorEndpoints.SetManifestEnabled)
	connectorEndpoints.DeleteManifest = platformAdmin("DeleteConnectorManifest")(connectorEndpoints.DeleteManifest)
	connectorEndpoints.ListManifests = signedIn("ListConnectorManifests")(connectorEndpoints.ListManifests)
	connectorEndpoints.GetManifest = signedIn("GetConnectorManifest")(connectorEndpoints.GetManifest)

	decisionEndpoints := decision.MakeEndpoints(s)
	decisionEndpoints.ListDecisions = protected("ListDecisions")(decisionEndpoints.ListDecisions)
	decisionEndpoints.ListSummaries = protected("ListDecisionSummaries")(decisionEndpoints.ListSummaries)
	decisionEndpoints.GetDecision = protected("GetDecision")(decisionEndpoints.GetDecision)
	decisionEndpoints.CreateDecision = modelChange("CreateDecision")(decisionEndpoints.CreateDecision)
	decisionEndpoints.DeleteDecision = modelChange("DeleteDecision")(decisionEndpoints.DeleteDecision)
	// Routed and never wrapped, between two neighbours that are gated. Creating
	// a decision needed the designer role and deleting one did too, while
	// rewriting one needed nothing beyond a login — and rewriting is the more
	// powerful of the three. Proven against a running server: the same account
	// was refused a create with 401 and allowed an update with 200, which left
	// the table with zero rules and zero inputs. A DMN table with no rules
	// matches nothing, and a decision point that matches nothing is an incident
	// on every instance that reaches it.
	decisionEndpoints.UpdateDecision = modelChange("UpdateDecision")(decisionEndpoints.UpdateDecision)
	decisionEndpoints.EvaluateDecision = protected("EvaluateDecision")(decisionEndpoints.EvaluateDecision)
	decisionEndpoints.DecisionImpact = protected("DecisionImpact")(decisionEndpoints.DecisionImpact)
	decisionEndpoints.RunTests = protected("RunDecisionTests")(decisionEndpoints.RunTests)
	decisionEndpoints.ListDecisionVersions = protected("ListDecisionVersions")(decisionEndpoints.ListDecisionVersions)
	// Making a version live changes what every step with no version binding
	// decides from then on — the same bar as saving one, and as promoting a
	// process version.
	decisionEndpoints.PromoteDecision = modelChange("PromoteDecision")(decisionEndpoints.PromoteDecision)
	// Importing stores decisions and can deploy a process, so it is gated as
	// a change to the models, preview or not: one gate, one endpoint.
	decisionEndpoints.ImportGrule = modelChange("ImportGruleRules")(decisionEndpoints.ImportGrule)

	// Registering a webhook creates a public address into this installation, so
	// it takes the same authority as changing a process: designer, not viewer.
	webhookEndpoints := webhook.MakeEndpoints(s)
	webhookEndpoints.ListWebhooks = protected("ListWebhooks")(webhookEndpoints.ListWebhooks)
	webhookEndpoints.CreateWebhook = designer("CreateWebhook")(webhookEndpoints.CreateWebhook)
	webhookEndpoints.SetWebhookEnabled = designer("SetWebhookEnabled")(webhookEndpoints.SetWebhookEnabled)
	webhookEndpoints.CloseLegacySignatures = designer("CloseLegacySignatures")(webhookEndpoints.CloseLegacySignatures)
	webhookEndpoints.DeleteWebhook = designer("DeleteWebhook")(webhookEndpoints.DeleteWebhook)
	// A simulation changes nothing, but it checks signatures with the
	// webhook's secret and names the instances waiting on its message: the
	// same people who set the webhook up, and nobody else.
	webhookEndpoints.SimulateDelivery = designer("SimulateWebhookDelivery")(webhookEndpoints.SimulateDelivery)

	// An outgoing webhook is a standing channel out of the project: every
	// event it is given is posted to an address somebody typed. Opening,
	// reopening or closing one is an administrator's act. Reading the list is
	// not, because a designer needs to know where a process's events go.
	outgoingWebhookEndpoints := outgoingwebhook.MakeEndpoints(s)
	outgoingWebhookEndpoints.ListOutgoingWebhooks = protected("ListOutgoingWebhooks")(outgoingWebhookEndpoints.ListOutgoingWebhooks)
	outgoingWebhookEndpoints.CreateOutgoingWebhook = adminOnly("CreateOutgoingWebhook")(outgoingWebhookEndpoints.CreateOutgoingWebhook)
	outgoingWebhookEndpoints.SetOutgoingWebhookEnabled = adminOnly("SetOutgoingWebhookEnabled")(outgoingWebhookEndpoints.SetOutgoingWebhookEnabled)
	outgoingWebhookEndpoints.DeleteOutgoingWebhook = adminOnly("DeleteOutgoingWebhook")(outgoingWebhookEndpoints.DeleteOutgoingWebhook)
	// A test posts to the address now, and the log holds what receivers
	// answered, which is theirs to say and not every reader's to see; moving a
	// delivery on or stopping it changes what leaves the project.
	outgoingWebhookEndpoints.SendOutgoingWebhookTest = adminOnly("SendOutgoingWebhookTest")(outgoingWebhookEndpoints.SendOutgoingWebhookTest)
	outgoingWebhookEndpoints.ListOutgoingWebhookDeliveries = adminOnly("ListOutgoingWebhookDeliveries")(outgoingWebhookEndpoints.ListOutgoingWebhookDeliveries)
	outgoingWebhookEndpoints.RetryOutgoingWebhookDelivery = adminOnly("RetryOutgoingWebhookDelivery")(outgoingWebhookEndpoints.RetryOutgoingWebhookDelivery)
	outgoingWebhookEndpoints.StopOutgoingWebhookDelivery = adminOnly("StopOutgoingWebhookDelivery")(outgoingWebhookEndpoints.StopOutgoingWebhookDelivery)

	definitionEndpoints := definition.MakeEndpoints(s)

	// An environment names a database and the credentials to reach it, so every
	// operation on one is administrative — reading the list included, because
	// the list says where each runtime lives.
	environmentEndpoints := environment.MakeEndpoints(s)
	environmentEndpoints.ListEnvironments = adminOnly("ListEnvironments")(environmentEndpoints.ListEnvironments)
	environmentEndpoints.SaveEnvironment = adminOnly("SaveEnvironment")(environmentEndpoints.SaveEnvironment)
	environmentEndpoints.DeleteEnvironment = adminOnly("DeleteEnvironment")(environmentEndpoints.DeleteEnvironment)
	// Takes a host and a port and reports what happened to the attempt, which is
	// a network probe. The setup wizard's public equivalent closes as soon as the
	// installation is configured; this is the one that replaces it.
	environmentEndpoints.TestConnection = adminOnly("TestEnvironmentConnection")(environmentEndpoints.TestConnection)
	// Which runtime this is, and the project's environments by name: anyone
	// working in the project sees where they are working.
	environmentEndpoints.CurrentRuntime = protected("CurrentEnvironmentRuntime")(environmentEndpoints.CurrentRuntime)

	// Reading a project's participants is ordinary work — a designer picking an
	// assignee needs it. Importing is not: it takes an endpoint address or a
	// database connection and a query, which are a network probe and arbitrary
	// SQL respectively, so it takes the designer role at least.
	// An approval line is a process definition written as data, so defining
	// one changes what a runtime runs, as an import does. Submitting,
	// reading and deciding are anybody's who is signed in: the service and
	// the task's own rules decide who may decide what.
	approvalEndpoints := approval.MakeEndpoints(s)
	approvalEndpoints.DefineApprovalLine = modelChange("DefineApprovalLine")(approvalEndpoints.DefineApprovalLine)
	approvalEndpoints.GetApprovalLine = protected("GetApprovalLine")(approvalEndpoints.GetApprovalLine)
	approvalEndpoints.SubmitApproval = protected("SubmitApproval")(approvalEndpoints.SubmitApproval)
	approvalEndpoints.GetApprovalRequest = protected("GetApprovalRequest")(approvalEndpoints.GetApprovalRequest)
	approvalEndpoints.ListApprovalRequests = protected("ListApprovalRequests")(approvalEndpoints.ListApprovalRequests)
	approvalEndpoints.DecideApproval = protected("DecideApproval")(approvalEndpoints.DecideApproval)
	// Moving requests onto a newer line is a migration of running instances,
	// an administrator's as MigrateInstances is; so is the preview of it.
	approvalEndpoints.ListApprovalsBehind = adminOnly("ListApprovalsBehind")(approvalEndpoints.ListApprovalsBehind)
	approvalEndpoints.MoveApprovals = adminOnly("MoveApprovals")(approvalEndpoints.MoveApprovals)

	participantEndpoints := participant.MakeEndpoints(s)
	participantEndpoints.ListParticipants = protected("ListParticipants")(participantEndpoints.ListParticipants)
	participantEndpoints.ListParticipantGroups = protected("ListParticipantGroups")(participantEndpoints.ListParticipantGroups)
	participantEndpoints.ImportParticipants = designer("ImportParticipants")(participantEndpoints.ImportParticipants)
	// A check reads the same source an import does, and the directory it
	// would land in, so it takes the same role.
	participantEndpoints.CheckParticipantImport = designer("CheckParticipantImport")(participantEndpoints.CheckParticipantImport)
	// Setting somebody's password takes their sign-in, as much as removing
	// them does, so it takes the same role.
	participantEndpoints.SetParticipantPassword = designer("SetParticipantPassword")(participantEndpoints.SetParticipantPassword)
	// The report reads out the organization's Users' names and addresses, and
	// filling it writes the directory, so both take the role an import takes.
	participantEndpoints.ListDirectoryGaps = designer("ListDirectoryGaps")(participantEndpoints.ListDirectoryGaps)
	participantEndpoints.FillDirectoryGaps = designer("FillDirectoryGaps")(participantEndpoints.FillDirectoryGaps)
	participantEndpoints.ListParticipantUses = designer("ListParticipantUses")(participantEndpoints.ListParticipantUses)
	participantEndpoints.CleanUpParticipants = designer("CleanUpParticipants")(participantEndpoints.CleanUpParticipants)
	// The tasks nobody can act on are an operator's to hand over, and the
	// report names who each task is waiting for, as the task list does.
	participantEndpoints.ListStrandedTasks = operator("ListStrandedTasks")(participantEndpoints.ListStrandedTasks)
	// Deactivating somebody takes their sign-in and stops their work, as
	// removing them does, so it takes the role a removal takes; what they hold
	// is read by the same role, for the dialog that asks what becomes of it.
	// The tasks it moves are still moved under the hand-over rules.
	participantEndpoints.ListHeldTasks = designer("ListParticipantHeldTasks")(participantEndpoints.ListHeldTasks)
	participantEndpoints.SetParticipantActive = designer("SetParticipantActive")(participantEndpoints.SetParticipantActive)
	// Putting somebody in a team or taking them out decides which tasks they
	// can claim, as an import's teams column does, so it takes the same role.
	participantEndpoints.SetParticipantGroups = designer("SetParticipantGroups")(participantEndpoints.SetParticipantGroups)
	participantEndpoints.SetParticipantAway = designer("SetParticipantAway")(participantEndpoints.SetParticipantAway)
	// Who a project can give work to is read by whoever reads People. Changing
	// it decides who can be offered and claim the project's tasks, as putting
	// somebody in a team does, so it takes the same role; a dry run reads out
	// who the change would leave out, so it takes that role too.
	participantEndpoints.GetPeopleScope = protected("GetPeopleScope")(participantEndpoints.GetPeopleScope)
	participantEndpoints.SetPeopleScope = designer("SetPeopleScope")(participantEndpoints.SetPeopleScope)
	// An organization's groups and who leads them are read by whoever reads
	// People. Moving a group or making somebody its head decides who rules
	// such as "the head of the starter's department" reach, as putting
	// somebody in a team does, so it takes the same role.
	participantEndpoints.ListOrganizationGroups = protected("ListOrganizationGroups")(participantEndpoints.ListOrganizationGroups)
	participantEndpoints.OrganizationGroupMembers = protected("ListOrganizationGroupMembers")(participantEndpoints.OrganizationGroupMembers)
	participantEndpoints.ChangeOrganizationGroup = designer("ChangeOrganizationGroup")(participantEndpoints.ChangeOrganizationGroup)
	participantEndpoints.CreateOrganizationGroup = designer("CreateOrganizationGroup")(participantEndpoints.CreateOrganizationGroup)
	participantEndpoints.DeleteOrganizationGroup = designer("DeleteOrganizationGroup")(participantEndpoints.DeleteOrganizationGroup)
	participantEndpoints.SetOrganizationGroupMember = designer("SetOrganizationGroupMember")(participantEndpoints.SetOrganizationGroupMember)
	participantEndpoints.RemoveOrganizationGroupMember = designer("RemoveOrganizationGroupMember")(participantEndpoints.RemoveOrganizationGroupMember)
	participantEndpoints.DeleteOrganizationPerson = designer("DeleteOrganizationPeople")(participantEndpoints.DeleteOrganizationPerson)
	participantEndpoints.MergeOrganizationPeople = designer("MergeOrganizationPeople")(participantEndpoints.MergeOrganizationPeople)
	participantEndpoints.ListOrganizationPeople = protected("ListOrganizationPeople")(participantEndpoints.ListOrganizationPeople)
	// Roles are read by whoever reads People. Making one or giving it to
	// somebody decides who a rule matching on it reaches, as putting
	// somebody in a team does, so it takes the same role.
	participantEndpoints.ListWorkflowRoles = protected("ListWorkflowRoles")(participantEndpoints.ListWorkflowRoles)
	participantEndpoints.CreateWorkflowRole = designer("CreateWorkflowRole")(participantEndpoints.CreateWorkflowRole)
	participantEndpoints.ChangeWorkflowRole = designer("ChangeWorkflowRole")(participantEndpoints.ChangeWorkflowRole)
	participantEndpoints.DeleteWorkflowRole = designer("DeleteWorkflowRole")(participantEndpoints.DeleteWorkflowRole)
	participantEndpoints.SetPersonRoles = designer("SetPersonRoles")(participantEndpoints.SetPersonRoles)
	// Forgetting a former name stops the processes naming it reaching whoever
	// had it, as renaming them would have, so it takes the role a rename takes.
	participantEndpoints.ForgetFormerName = designer("ForgetFormerName")(participantEndpoints.ForgetFormerName)
	// Sharing crosses from one organization to another, so it is an
	// administrator's to do on either side.
	participantEndpoints.SharePerson = adminOnly("ShareOrganizationPeople")(participantEndpoints.SharePerson)
	participantEndpoints.ListPersonShares = protected("ListOrganizationPeopleShares")(participantEndpoints.ListPersonShares)
	participantEndpoints.AcceptPersonShare = adminOnly("AcceptOrganizationPeopleShare")(participantEndpoints.AcceptPersonShare)
	participantEndpoints.EndPersonShare = adminOnly("EndOrganizationPeopleShare")(participantEndpoints.EndPersonShare)
	// Unlinking makes the next import ask again who a row is, so it takes
	// the role that accepts a share.
	participantEndpoints.UnlinkSharedPerson = adminOnly("UnlinkOrganizationSharedPerson")(participantEndpoints.UnlinkSharedPerson)
	participantEndpoints.ShareUnit = adminOnly("ShareOrganizationUnit")(participantEndpoints.ShareUnit)
	participantEndpoints.ListUnitShares = protected("ListOrganizationUnitShares")(participantEndpoints.ListUnitShares)
	participantEndpoints.AcceptUnitShare = adminOnly("AcceptOrganizationUnitShare")(participantEndpoints.AcceptUnitShare)
	participantEndpoints.EndUnitShare = adminOnly("EndOrganizationUnitShare")(participantEndpoints.EndUnitShare)
	// Finding duplicates compares every project's records, emails and field
	// values included, and is the first step of merging them, so it takes the
	// role that manages People.
	participantEndpoints.FindDuplicatePeople = designer("FindOrganizationPeopleDuplicates")(participantEndpoints.FindDuplicatePeople)
	participantEndpoints.ParticipantManagers = protected("ListParticipantManagers")(participantEndpoints.ParticipantManagers)
	participantEndpoints.ParticipantReports = protected("ListParticipantReports")(participantEndpoints.ParticipantReports)
	// Removing somebody takes the same role importing does — they are the same
	// act in opposite directions, and the removal is reversible by an import.
	participantEndpoints.RemoveParticipant = designer("RemoveParticipant")(participantEndpoints.RemoveParticipant)
	// A person's devices say where they can be reached, so who sees and
	// removes them is who manages the directory, not everybody who reads it.
	participantEndpoints.ListParticipantDevices = designer("ListParticipantDevices")(participantEndpoints.ListParticipantDevices)
	participantEndpoints.DeviceCounts = designer("CountParticipantDevices")(participantEndpoints.DeviceCounts)
	participantEndpoints.RemoveParticipantDevice = designer("RemoveParticipantDevice")(participantEndpoints.RemoveParticipantDevice)
	// The fields a project keeps about its people are read by whoever reads
	// People, and by the designer's rule pickers; defining them, and setting
	// anybody's values, is managing People. A person's values route work, so
	// no People sign-in can reach either.
	participantEndpoints.ListPersonFields = protected("ListPersonFields")(participantEndpoints.ListPersonFields)
	participantEndpoints.SavePersonField = designer("SavePersonField")(participantEndpoints.SavePersonField)
	participantEndpoints.DeletePersonField = designer("DeletePersonField")(participantEndpoints.DeletePersonField)
	// The fields are the organization's, so the organization's own routes
	// take the same roles as a project's.
	participantEndpoints.ListOrganizationPersonFields = protected("ListOrganizationPersonFields")(participantEndpoints.ListOrganizationPersonFields)
	participantEndpoints.SaveOrganizationPersonField = designer("SaveOrganizationPersonField")(participantEndpoints.SaveOrganizationPersonField)
	participantEndpoints.DeleteOrganizationPersonField = designer("DeleteOrganizationPersonField")(participantEndpoints.DeleteOrganizationPersonField)
	participantEndpoints.PreviewPeopleMatch = designer("PreviewPeopleMatch")(participantEndpoints.PreviewPeopleMatch)
	participantEndpoints.SetParticipantFields = designer("SetParticipantFields")(participantEndpoints.SetParticipantFields)

	// A directory source holds a connection string or an endpoint token, so
	// every operation on one is administrative — reading the list included,
	// because the list says where each directory lives.
	sourceEndpoints := participantsource.MakeEndpoints(s)
	sourceEndpoints.ListSources = adminOnly("ListParticipantSources")(sourceEndpoints.ListSources)
	sourceEndpoints.SaveSource = adminOnly("SaveParticipantSource")(sourceEndpoints.SaveSource)
	sourceEndpoints.DeleteSource = adminOnly("DeleteParticipantSource")(sourceEndpoints.DeleteSource)
	sourceEndpoints.SyncSource = adminOnly("SyncParticipantSource")(sourceEndpoints.SyncSource)
	sourceEndpoints.SyncPerson = adminOnly("SyncParticipantSourcePerson")(sourceEndpoints.SyncPerson)

	// Platform accounts are administrative in full, listing included: the list
	// is who can reconfigure this installation, which is the first thing an
	// attacker with a designer's token would want to read. They belong to no
	// organization, so an administrator role granted in one does not reach
	// them.
	accountEndpoints := platformuser.MakeEndpoints(s)
	accountEndpoints.ListAccounts = globalAdmin("ListPlatformUsers")(accountEndpoints.ListAccounts)
	accountEndpoints.SaveAccount = globalAdmin("SavePlatformUser")(accountEndpoints.SaveAccount)
	accountEndpoints.DeleteAccount = globalAdmin("DeletePlatformUser")(accountEndpoints.DeleteAccount)
	accountEndpoints.SetRoles = globalAdmin("SetPlatformRoles")(accountEndpoints.SetRoles)
	definitionEndpoints.ListDefinitions = protected("ListDefinitions")(definitionEndpoints.ListDefinitions)
	definitionEndpoints.CreateDefinition = modelChange("CreateDefinition")(definitionEndpoints.CreateDefinition)
	definitionEndpoints.GetDefinition = protected("GetDefinition")(definitionEndpoints.GetDefinition)
	definitionEndpoints.DeleteDefinition = modelChange("DeleteDefinition")(definitionEndpoints.DeleteDefinition)
	definitionEndpoints.ExportDefinition = protected("ExportDefinition")(definitionEndpoints.ExportDefinition)
	definitionEndpoints.ImportDefinition = modelChange("ImportDefinition")(definitionEndpoints.ImportDefinition)
	definitionEndpoints.ListJavaScriptConditions = protected("ListJavaScriptConditions")(definitionEndpoints.ListJavaScriptConditions)
	// Deliberately stricter than the javascript-conditions worklist beside it.
	// That one reports expressions; this one returns every script *body* in the
	// tenant in a single call, which is the sort of aggregate an ordinary
	// approver has no reason to pull. Admin and designer are the roles that
	// author and manage models, and so the roles that would act on it.
	definitionEndpoints.ListScriptTasks = designer("ListScriptTasks")(definitionEndpoints.ListScriptTasks)
	// Promoting is a write that changes which model every future instance runs,
	// so it takes the designer role rather than the read role — the same bar as
	// deploying the version in the first place.
	definitionEndpoints.PromoteDefinition = modelChange("PromoteDefinition")(definitionEndpoints.PromoteDefinition)
	definitionEndpoints.ListDefinitionVersions = protected("ListDefinitionVersions")(definitionEndpoints.ListDefinitionVersions)
	definitionEndpoints.ListLiveVersions = protected("ListLiveVersions")(definitionEndpoints.ListLiveVersions)
	// Scheduling and cancelling change which model future instances run, so they
	// take the designer role — the same bar as promoting now.
	definitionEndpoints.ScheduleDefinition = modelChange("ScheduleDefinition")(definitionEndpoints.ScheduleDefinition)
	definitionEndpoints.CancelScheduledDefinition = modelChange("CancelScheduledDefinition")(definitionEndpoints.CancelScheduledDefinition)
	// Reading a schedule is reading the process. Pausing and resuming decide
	// whether the live model starts runs by itself, so they take the same bar
	// as choosing which model is live.
	definitionEndpoints.GetStartSchedule = protected("GetStartSchedule")(definitionEndpoints.GetStartSchedule)
	definitionEndpoints.PauseStartSchedule = modelChange("PauseStartSchedule")(definitionEndpoints.PauseStartSchedule)
	definitionEndpoints.ResumeStartSchedule = modelChange("ResumeStartSchedule")(definitionEndpoints.ResumeStartSchedule)
	// Administrative rather than designer: this rewrites instances that have
	// already been started — somebody's purchase order, somebody's leave
	// request — where every other action on this page only decides what future
	// instances will run.
	definitionEndpoints.MigrateInstances = adminOnly("MigrateInstances")(definitionEndpoints.MigrateInstances)

	// A worker of a suspended organization finishes what it holds — complete,
	// fail, keep — and fetches nothing new: the claim leaves the
	// organization's tasks where they are.
	worker := f.WorkerChain
	externalTaskEndpoints := external_task.MakeEndpoints(s)
	externalTaskEndpoints.FetchAndLockExternal = worker("FetchAndLockExternal")(externalTaskEndpoints.FetchAndLockExternal)
	externalTaskEndpoints.CompleteExternal = worker("CompleteExternal")(externalTaskEndpoints.CompleteExternal)
	externalTaskEndpoints.HandleExternalFailure = worker("HandleExternalFailure")(externalTaskEndpoints.HandleExternalFailure)
	// Keeping a task is part of working it, so it takes what completing it
	// takes: a signed-in account of the task's organization, and the worker id
	// that holds the lock.
	externalTaskEndpoints.ExtendExternalLock = worker("ExtendExternalLock")(externalTaskEndpoints.ExtendExternalLock)
	externalTaskEndpoints.ListExternalTaskWorkers = protected("ListExternalTaskWorkers")(externalTaskEndpoints.ListExternalTaskWorkers)

	incidentEndpoints := incident.MakeEndpoints(s)
	incidentEndpoints.ListIncidents = protected("ListIncidents")(incidentEndpoints.ListIncidents)
	incidentEndpoints.ResolveIncident = operator("ResolveIncident")(incidentEndpoints.ResolveIncident)

	// Reading an instance's deviations takes what reading its audit trail takes:
	// a signed-in account of the instance's organization. The ledger repository
	// answers a foreign instance as not found.
	deviationEndpoints := deviation.MakeEndpoints(s)
	deviationEndpoints.ListInstanceDeviations = protected("ListInstanceDeviations")(deviationEndpoints.ListInstanceDeviations)
	// Administrative, as migrating instances is: this ends, holds or moves on
	// work that has already been started — somebody's purchase order,
	// somebody's leave request — outside what its process says. A preview is
	// gated too: it reads the instance. The service asks again who is calling,
	// so the command is not open to a caller that reaches it by another road.
	deviationEndpoints.DeviateInstance = adminOnly("DeviateInstance")(deviationEndpoints.DeviateInstance)
	// The requests a waive, or a migration that loosens a rule, waits on are
	// an administrator's to read and to decide, in the organization the
	// request is for: the queue and a single request show what was asked and
	// why, and a decision carries it out or ends it. The reads are gated as
	// the decisions are — a request holds an instance's values and who holds
	// its work. The service asks again who is calling, and it, not this gate,
	// is what keeps whoever asked from approving their own request.
	deviationEndpoints.ListDeviationRequests = adminOnly("ListDeviationRequests")(deviationEndpoints.ListDeviationRequests)
	deviationEndpoints.GetDeviationRequest = adminOnly("GetDeviationRequest")(deviationEndpoints.GetDeviationRequest)
	deviationEndpoints.ApproveDeviationRequest = adminOnly("ApproveDeviationRequest")(deviationEndpoints.ApproveDeviationRequest)
	deviationEndpoints.RejectDeviationRequest = adminOnly("RejectDeviationRequest")(deviationEndpoints.RejectDeviationRequest)

	// Reading whether an instance is held takes what reading its audit trail
	// takes: a signed-in account of the instance's organization. Placing and
	// releasing a hold decide whether a business record outlives its
	// retention period, which is an administrator's call; the service asks
	// again who is calling. The project's list shows who placed each hold and
	// why, and is an administrator's too.
	// Inbox apps are keys that act for the organization's people, so only its
	// administrators make, rotate or revoke them, or see them listed.
	inboxAppEndpoints := inboxapp.MakeEndpoints(s)
	inboxAppEndpoints.ListInboxApps = adminOnly("ListInboxApps")(inboxAppEndpoints.ListInboxApps)
	inboxAppEndpoints.CreateInboxApp = adminOnly("CreateInboxApp")(inboxAppEndpoints.CreateInboxApp)
	inboxAppEndpoints.RotateInboxApp = adminOnly("RotateInboxApp")(inboxAppEndpoints.RotateInboxApp)
	inboxAppEndpoints.RevokeInboxApp = adminOnly("RevokeInboxApp")(inboxAppEndpoints.RevokeInboxApp)
	inboxAppEndpoints.GetPersonalKeyPolicy = adminOnly("GetPersonalKeyPolicy")(inboxAppEndpoints.GetPersonalKeyPolicy)
	inboxAppEndpoints.SetPersonalKeyPolicy = adminOnly("SetPersonalKeyPolicy")(inboxAppEndpoints.SetPersonalKeyPolicy)

	holdEndpoints := retentionhold.MakeEndpoints(s)
	holdEndpoints.GetInstanceHold = protected("GetInstanceHold")(holdEndpoints.GetInstanceHold)
	holdEndpoints.HoldInstance = adminOnly("HoldInstance")(holdEndpoints.HoldInstance)
	holdEndpoints.ReleaseInstanceHold = adminOnly("ReleaseInstanceHold")(holdEndpoints.ReleaseInstanceHold)
	holdEndpoints.ListRetentionHolds = adminOnly("ListRetentionHolds")(holdEndpoints.ListRetentionHolds)

	// A process's retention period decides when its records are removed, so
	// setting one is an administrator's; the service asks again who is
	// calling. How long a project's processes are kept is no secret from the
	// people who read the project.
	periodEndpoints := retentionperiod.MakeEndpoints(s)
	periodEndpoints.SetRetentionPeriod = adminOnly("SetRetentionPeriod")(periodEndpoints.SetRetentionPeriod)
	periodEndpoints.ListRetentionPeriods = protected("ListRetentionPeriods")(periodEndpoints.ListRetentionPeriods)
	periodEndpoints.RetentionPeriodHistory = protected("RetentionPeriodHistory")(periodEndpoints.RetentionPeriodHistory)

	// An organization's retention periods decide when its data goes, so
	// changing one is an administrator's; the service asks again who is
	// calling. Its members may read them.
	orgRetentionEndpoints := organizationretention.MakeEndpoints(s)
	orgRetentionEndpoints.SetOrganizationRetention = adminOnly("SetOrganizationRetention")(orgRetentionEndpoints.SetOrganizationRetention)
	orgRetentionEndpoints.ListOrganizationRetention = protected("ListOrganizationRetention")(orgRetentionEndpoints.ListOrganizationRetention)
	orgRetentionEndpoints.OrganizationRetentionHistory = protected("OrganizationRetentionHistory")(orgRetentionEndpoints.OrganizationRetentionHistory)

	// Reading the archive takes what reading a live instance takes: a
	// signed-in account of the project's organization. The repository answers
	// another organization's archive as not found.
	archiveEndpoints := archive.MakeEndpoints(s)
	archiveEndpoints.ListArchivedInstances = protected("ListArchivedInstances")(archiveEndpoints.ListArchivedInstances)
	archiveEndpoints.GetArchivedInstance = protected("GetArchivedInstance")(archiveEndpoints.GetArchivedInstance)

	// The server's settings are every organization's: a mail server, a
	// retention period, a worker count. So reading and changing them is a
	// platform administrator's, reading included, since the page also shows
	// what the environment sets. The service asks again who is calling.
	serverSettingEndpoints := serversetting.MakeEndpoints(s)
	serverSettingEndpoints.ListServerSettings = platformAdmin("ListServerSettings")(serverSettingEndpoints.ListServerSettings)
	serverSettingEndpoints.ChangeServerSetting = platformAdmin("ChangeServerSetting")(serverSettingEndpoints.ChangeServerSetting)
	serverSettingEndpoints.ServerSettingHistory = platformAdmin("ServerSettingHistory")(serverSettingEndpoints.ServerSettingHistory)

	// Which version this installation runs and what an upgrade would change is
	// about every organization on it, so it is a platform administrator's,
	// reading included. The service asks again who is calling.
	upgradeEndpoints := upgrade.MakeEndpoints(s)
	upgradeEndpoints.UpgradeStatus = platformAdmin("UpgradeStatus")(upgradeEndpoints.UpgradeStatus)
	upgradeEndpoints.CheckForUpgrade = platformAdmin("CheckForUpgrade")(upgradeEndpoints.CheckForUpgrade)
	upgradeEndpoints.StartUpgrade = platformAdmin("StartUpgrade")(upgradeEndpoints.StartUpgrade)

	// Which servers this one takes releases from and gives them to is about
	// every organization on it, so it is a platform administrator's, reading
	// included. The handshake is public: it comes from the other server, with
	// no account, and the one-time code admits it. The service asks again who
	// is calling.
	connectionEndpoints := serverconnection.MakeEndpoints(s)
	connectionEndpoints.ListServerConnections = platformAdmin("ListServerConnections")(connectionEndpoints.ListServerConnections)
	connectionEndpoints.MakeServerConnectionCode = platformAdmin("MakeServerConnectionCode")(connectionEndpoints.MakeServerConnectionCode)
	connectionEndpoints.CreateServerConnection = platformAdmin("CreateServerConnection")(connectionEndpoints.CreateServerConnection)
	connectionEndpoints.AcceptServerConnection = platformAdmin("AcceptServerConnection")(connectionEndpoints.AcceptServerConnection)
	connectionEndpoints.RemoveServerConnection = platformAdmin("RemoveServerConnection")(connectionEndpoints.RemoveServerConnection)
	connectionEndpoints.AnswerServerHandshake = public("AnswerServerHandshake")(connectionEndpoints.AnswerServerHandshake)
	connectionEndpoints.CollectReleases = platformAdmin("CollectReleases")(connectionEndpoints.CollectReleases)
	// A server checking in presents the connection's token, not an account.
	connectionEndpoints.AnswerReleaseCollection = public("AnswerReleaseCollection")(connectionEndpoints.AnswerReleaseCollection)
	connectionEndpoints.AnswerReleaseReport = public("AnswerReleaseReport")(connectionEndpoints.AnswerReleaseReport)
	// Sending a release, and seeing where it got, are release steps like the
	// others: a model change.
	connectionEndpoints.SendRelease = modelChange("SendRelease")(connectionEndpoints.SendRelease)
	connectionEndpoints.ListReleaseDeliveries = modelChange("ListReleaseDeliveries")(connectionEndpoints.ListReleaseDeliveries)

	// Which machines run the installation is about every organization on it,
	// as its connections are: a platform administrator's. The service asks
	// again who is calling.
	machineEndpoints := machine.MakeEndpoints(s)
	machineEndpoints.ListMachines = platformAdmin("ListMachines")(machineEndpoints.ListMachines)
	machineEndpoints.ForgetMachine = platformAdmin("ForgetMachine")(machineEndpoints.ForgetMachine)
	machineEndpoints.ChangeMachineRole = platformAdmin("ChangeMachineRole")(machineEndpoints.ChangeMachineRole)
	machineEndpoints.MakeMachineJoin = platformAdmin("MakeMachineJoin")(machineEndpoints.MakeMachineJoin)
	machineEndpoints.ListMachineJoins = platformAdmin("ListMachineJoins")(machineEndpoints.ListMachineJoins)
	machineEndpoints.AcceptMachineJoin = platformAdmin("AcceptMachineJoin")(machineEndpoints.AcceptMachineJoin)
	machineEndpoints.RemoveMachineJoin = platformAdmin("RemoveMachineJoin")(machineEndpoints.RemoveMachineJoin)
	// RequestMachineJoin and CollectMachineJoin are a new machine's, with no
	// account here: the one-time code admits them, and the service checks it.
	machineEndpoints.RequestMachineJoin = public("RequestMachineJoin")(machineEndpoints.RequestMachineJoin)
	machineEndpoints.CollectMachineJoin = public("CollectMachineJoin")(machineEndpoints.CollectMachineJoin)

	// The platform team belongs to no organization. Any signed-in account may
	// ask what it is on the platform, and take up an offer of the ownership
	// made to it; the rest is the team's, and what only the owner may do the
	// service decides.
	team := f.TeamChain
	teamEndpoints := platformteam.MakeEndpoints(s)
	teamEndpoints.Standing = signedIn("PlatformStanding")(teamEndpoints.Standing)
	teamEndpoints.AcceptOwnership = signedIn("AcceptPlatformOwnership")(teamEndpoints.AcceptOwnership)
	teamEndpoints.ListTeam = team("ListPlatformTeam")(teamEndpoints.ListTeam)
	teamEndpoints.AddSuperAdmin = team("AddSuperAdmin")(teamEndpoints.AddSuperAdmin)
	teamEndpoints.CreateSuperAdmin = team("CreateSuperAdmin")(teamEndpoints.CreateSuperAdmin)
	teamEndpoints.RemoveSuperAdmin = team("RemoveSuperAdmin")(teamEndpoints.RemoveSuperAdmin)
	teamEndpoints.OfferOwnership = team("OfferPlatformOwnership")(teamEndpoints.OfferOwnership)
	teamEndpoints.WithdrawOwnership = team("WithdrawPlatformOwnershipOffer")(teamEndpoints.WithdrawOwnership)
	teamEndpoints.ListPlatformOrganizations = team("ListPlatformOrganizations")(teamEndpoints.ListPlatformOrganizations)
	teamEndpoints.SuspendOrganization = team("SuspendOrganization")(teamEndpoints.SuspendOrganization)
	teamEndpoints.ReactivateOrganization = team("ReactivateOrganization")(teamEndpoints.ReactivateOrganization)
	teamEndpoints.CreatePlatformOrganization = team("CreatePlatformOrganization")(teamEndpoints.CreatePlatformOrganization)
	teamEndpoints.AddOrganizationAdministrator = team("AddOrganizationAdministrator")(teamEndpoints.AddOrganizationAdministrator)
	teamEndpoints.DeletePlatformOrganization = team("DeletePlatformOrganization")(teamEndpoints.DeletePlatformOrganization)
	teamEndpoints.Overview = team("PlatformOverview")(teamEndpoints.Overview)
	teamEndpoints.ListMyAssignments = team("ListMyAssignments")(teamEndpoints.ListMyAssignments)
	teamEndpoints.AssignToOrganization = team("AssignToOrganization")(teamEndpoints.AssignToOrganization)
	teamEndpoints.EndAssignment = team("EndAssignment")(teamEndpoints.EndAssignment)
	teamEndpoints.ListOrganizationAssignments = team("ListOrganizationAssignments")(teamEndpoints.ListOrganizationAssignments)
	// Who of the team was let into an organization is its administrators'
	// to read, in their own organization.
	teamEndpoints.ListPlatformAccess = adminOnly("ListPlatformAccess")(teamEndpoints.ListPlatformAccess)

	// Retrying or cancelling many instances at once runs the organization
	// day to day, as resolving one incident does. The service asks again who
	// is calling, and refuses a cancel to anybody but an administrator, as a
	// cancel of one instance is refused.
	batchEndpoints := batchoperation.MakeEndpoints(s)
	batchEndpoints.StartBatchOperation = operator("StartBatchOperation")(batchEndpoints.StartBatchOperation)
	batchEndpoints.GetBatchOperation = operator("GetBatchOperation")(batchEndpoints.GetBatchOperation)
	batchEndpoints.ListBatchOperations = operator("ListBatchOperations")(batchEndpoints.ListBatchOperations)
	batchEndpoints.BatchOperationItems = operator("BatchOperationItems")(batchEndpoints.BatchOperationItems)
	batchEndpoints.StopBatchOperation = operator("StopBatchOperation")(batchEndpoints.StopBatchOperation)

	// The audit log names every person's acts on every instance of the
	// organization, which no one project's view shows: an administrator's.
	// The service asks again, of the organization the request acts in.
	operationLogEndpoints := operationlog.MakeEndpoints(s)
	operationLogEndpoints.ListOperations = adminOnly("ListOperations")(operationLogEndpoints.ListOperations)
	// Its archived months are the same log, kept sealed.
	operationLogEndpoints.ListArchive = adminOnly("ListAuditArchive")(operationLogEndpoints.ListArchive)
	operationLogEndpoints.OpenArchive = adminOnly("OpenAuditArchive")(operationLogEndpoints.OpenArchive)
	operationLogEndpoints.ArchiveCSV = adminOnly("ExportAuditArchive")(operationLogEndpoints.ArchiveCSV)

	organizationEndpoints := organization.MakeEndpoints(s)
	// Was public: logging and nothing else, so any signed-in account could
	// create organizations over HTTP, and anybody at all over the gRPC
	// listener, which authenticates nothing. Names are unique, so it doubled as
	// a way to squat on one and to learn which already existed.
	//
	// A new organization is nobody's yet, and it turns an installation of one
	// organization into one of several, which is what hands what they all
	// share to the operator's platform administrators. Neither is an
	// organization's own business, so a role granted in one does not reach it.
	organizationEndpoints.CreateOrganization = globalAdmin("CreateOrganization")(organizationEndpoints.CreateOrganization)
	organizationEndpoints.GetOrganization = protected("GetOrganization")(organizationEndpoints.GetOrganization)
	organizationEndpoints.ListOrganizations = protected("ListOrganizations")(organizationEndpoints.ListOrganizations)
	organizationEndpoints.UpdateOrganization = adminOnly("UpdateOrganization")(organizationEndpoints.UpdateOrganization)
	organizationEndpoints.DeleteOrganization = adminOnly("DeleteOrganization")(organizationEndpoints.DeleteOrganization)

	processEndpoints := process.MakeEndpoints(s)
	processEndpoints.StartProcess = protected("StartProcess")(processEndpoints.StartProcess)
	processEndpoints.GetInstance = protected("GetInstance")(processEndpoints.GetInstance)
	processEndpoints.GetInstanceStepCandidates = protected("GetInstanceStepCandidates")(processEndpoints.GetInstanceStepCandidates)
	processEndpoints.ListInstances = protected("ListInstances")(processEndpoints.ListInstances)
	processEndpoints.GetExecutionPath = protected("GetExecutionPath")(processEndpoints.GetExecutionPath)
	processEndpoints.GetAuditLogs = protected("GetAuditLogs")(processEndpoints.GetAuditLogs)
	processEndpoints.GetProcessStatistics = protected("GetProcessStatistics")(processEndpoints.GetProcessStatistics)
	processEndpoints.WaitingByStep = protected("WaitingByStep")(processEndpoints.WaitingByStep)
	processEndpoints.Deadlines = protected("Deadlines")(processEndpoints.Deadlines)
	processEndpoints.ActivateAdHocTask = operator("ActivateAdHocTask")(processEndpoints.ActivateAdHocTask)
	processEndpoints.BroadcastSignal = operator("BroadcastSignal")(processEndpoints.BroadcastSignal)
	processEndpoints.SendMessage = protected("SendMessage")(processEndpoints.SendMessage)
	processEndpoints.ExecuteScript = designer("ExecuteScript")(processEndpoints.ExecuteScript)
	processEndpoints.ListSubProcesses = protected("ListSubProcesses")(processEndpoints.ListSubProcesses)
	// ExportOCEL was registered as a route and never wrapped, so nothing resolved
	// a tenant for it. The transport chain still refused anonymous callers, so
	// this was never a disclosure — but the endpoint reached the repository with
	// no identity, and under METIS_FEATURE_STRICT_TENANT_SCOPE that is answered
	// with nothing. The export returned 200 and an empty log: every event and
	// object silently missing, on the endpoint whose whole purpose is to hand a
	// project's history to a mining tool.
	//
	// protected rather than a role-restricted chain, to match GetAuditLogs —
	// this is the same data at project scope rather than instance scope.
	processEndpoints.ExportOCEL = protected("ExportOCEL")(processEndpoints.ExportOCEL)

	projectEndpoints := project.MakeEndpoints(s)
	projectEndpoints.CreateProject = adminOnly("CreateProject")(projectEndpoints.CreateProject)
	projectEndpoints.GetProject = protected("GetProject")(projectEndpoints.GetProject)
	projectEndpoints.ListProjects = protected("ListProjects")(projectEndpoints.ListProjects)
	projectEndpoints.UpdateProject = adminOnly("UpdateProject")(projectEndpoints.UpdateProject)
	projectEndpoints.DeleteProject = adminOnly("DeleteProject")(projectEndpoints.DeleteProject)

	setupEndpoints := setup.MakeEndpoints(s)
	setupEndpoints.GetSetupStatusEndpoint = public("GetSetupStatus")(setupEndpoints.GetSetupStatusEndpoint)
	setupEndpoints.SetupEndpoint = public("Setup")(setupEndpoints.SetupEndpoint)
	setupEndpoints.TestConnectionEndpoint = public("TestConnection")(setupEndpoints.TestConnectionEndpoint)

	taskEndpoints := task.MakeEndpoints(s)
	taskEndpoints.GetTask = protected("GetTask")(taskEndpoints.GetTask)
	taskEndpoints.ListTasks = protected("ListTasks")(taskEndpoints.ListTasks)
	taskEndpoints.ListTasksByAssignee = protected("ListTasksByAssignee")(taskEndpoints.ListTasksByAssignee)
	taskEndpoints.ListTasksByCandidates = protected("ListTasksByCandidates")(taskEndpoints.ListTasksByCandidates)
	taskEndpoints.ClaimTask = protected("ClaimTask")(taskEndpoints.ClaimTask)
	taskEndpoints.UnclaimTask = protected("UnclaimTask")(taskEndpoints.UnclaimTask)
	taskEndpoints.RematchTask = protected("RematchTask")(taskEndpoints.RematchTask)
	// Administrators only, which the service decides holding the task row, as
	// for every other hand-over.
	taskEndpoints.ForwardTask = protected("ForwardTask")(taskEndpoints.ForwardTask)
	taskEndpoints.DelegateTask = protected("DelegateTask")(taskEndpoints.DelegateTask)
	taskEndpoints.CompleteTask = protected("CompleteTask")(taskEndpoints.CompleteTask)
	taskEndpoints.UpdateTask = protected("UpdateTask")(taskEndpoints.UpdateTask)
	taskEndpoints.AssignTask = protected("AssignTask")(taskEndpoints.AssignTask)
	taskEndpoints.ResolveTask = protected("ResolveTask")(taskEndpoints.ResolveTask)
	taskEndpoints.ListDelegatedTasks = protected("ListDelegatedTasks")(taskEndpoints.ListDelegatedTasks)

	userEndpoints := user.MakeEndpoints(s)
	userEndpoints.GetUser = protected("GetUser")(userEndpoints.GetUser)
	// Creating a user is at least as privileged as updating one, and both of
	// those are adminOnly. This was public: the endpoint chain applied logging
	// and nothing else, so any authenticated caller — at any privilege level —
	// could post a user carrying roles:["admin"] and an organization of their
	// choosing, then log in as an administrator of someone else's tenant.
	//
	// The initial administrator is seeded by setup directly, not through this
	// endpoint, so nothing legitimate depended on it being open.
	userEndpoints.CreateUser = adminOnly("CreateUser")(userEndpoints.CreateUser)
	userEndpoints.UpdateUser = adminOnly("UpdateUser")(userEndpoints.UpdateUser)
	userEndpoints.DeleteUser = adminOnly("DeleteUser")(userEndpoints.DeleteUser)
	// An administrator of the organization the request is for grants roles
	// there. The account, and any role it holds in every organization, are
	// UpdateUser's — and the service asks a platform administrator for those.
	userEndpoints.SetOrganizationRoles = adminOnly("SetOrganizationRoles")(userEndpoints.SetOrganizationRoles)
	// Setting somebody else's password takes their sign-in, so it asks what
	// deleting them asks; the service narrows it to accounts the caller
	// administers everywhere they belong.
	userEndpoints.ResetUserPassword = adminOnly("ResetUserPassword")(userEndpoints.ResetUserPassword)
	userEndpoints.Login = public("Login")(userEndpoints.Login)
	// The steps after a password are public for the reason the password is:
	// nobody is signed in yet. Each acts only on the account its challenge
	// names, and a challenge is good for its own step alone.
	userEndpoints.SignInWithCode = public("SignInWithCode")(userEndpoints.SignInWithCode)
	userEndpoints.BeginEnrolment = public("BeginSecondFactorEnrolment")(userEndpoints.BeginEnrolment)
	userEndpoints.ConfirmEnrolment = public("ConfirmSecondFactorEnrolment")(userEndpoints.ConfirmEnrolment)
	userEndpoints.SecondFactorStatus = protected("GetSecondFactorStatus")(userEndpoints.SecondFactorStatus)
	userEndpoints.RegenerateRecoveryCodes = protected("RegenerateRecoveryCodes")(userEndpoints.RegenerateRecoveryCodes)
	// Removing somebody's authenticator app takes their second factor, so it
	// asks what resetting their password asks.
	userEndpoints.ResetSecondFactor = adminOnly("ResetSecondFactor")(userEndpoints.ResetSecondFactor)

	// People sign in on their own route, with their own tokens. The sign-in is
	// public for the reason the platform's is; everything else People reach is
	// on the person chain, which admits a signed-in person and nobody else.
	peopleEndpoints := people.MakeEndpoints(s)
	peopleEndpoints.SignIn = public("SignInPerson")(peopleEndpoints.SignIn)
	peopleEndpoints.Me = person("GetSignedInPerson")(peopleEndpoints.Me)
	peopleEndpoints.PersonTasks = person("ListPersonTasks")(peopleEndpoints.PersonTasks)
	peopleEndpoints.PersonProjects = person("ListPersonProjects")(peopleEndpoints.PersonProjects)
	peopleEndpoints.PersonTask = person("GetPersonTask")(peopleEndpoints.PersonTask)
	peopleEndpoints.ClaimPersonTask = person("ClaimPersonTask")(peopleEndpoints.ClaimPersonTask)
	peopleEndpoints.ReleasePersonTask = person("ReleasePersonTask")(peopleEndpoints.ReleasePersonTask)
	peopleEndpoints.CompletePersonTask = person("CompletePersonTask")(peopleEndpoints.CompletePersonTask)
	peopleEndpoints.ReadTaskLink = public("ReadTaskLink")(peopleEndpoints.ReadTaskLink)
	peopleEndpoints.CompleteByTaskLink = public("CompleteByTaskLink")(peopleEndpoints.CompleteByTaskLink)
	peopleEndpoints.ListAPIKeys = person("ListPersonAPIKeys")(peopleEndpoints.ListAPIKeys)
	peopleEndpoints.CreateAPIKey = person("CreatePersonAPIKey")(peopleEndpoints.CreateAPIKey)
	peopleEndpoints.RevokeAPIKey = person("RevokePersonAPIKey")(peopleEndpoints.RevokeAPIKey)
	// A person's own app registers their phone with their API key, so these
	// take a key as a sign-in does; each acts only on the person it names.
	peopleEndpoints.ListDevices = person("ListPersonDevices")(peopleEndpoints.ListDevices)
	peopleEndpoints.RegisterDevice = person("RegisterPersonDevice")(peopleEndpoints.RegisterDevice)
	peopleEndpoints.RemoveDevice = person("RemovePersonDevice")(peopleEndpoints.RemoveDevice)
	userEndpoints.ListUsers = protected("ListUsers")(userEndpoints.ListUsers)
	// Self-service, so protected rather than adminOnly: changing your own
	// password is the one thing here every account must be able to do. It was
	// routed and wrapped by nothing at all, which is a different problem — the
	// transport chain still demanded a token, but no tenant was resolved, so
	// the endpoint reached the repository with no identity.
	userEndpoints.ChangePassword = protected("ChangePassword")(userEndpoints.ChangePassword)
	userEndpoints.SignOut = protected("SignOut")(userEndpoints.SignOut)
	// Self-service too: the Profile page saved through UpdateUser above, which
	// is adminOnly, so for everybody else it failed. These act only on the
	// account the session names, and change only its names and email.
	userEndpoints.GetOwnProfile = protected("GetOwnProfile")(userEndpoints.GetOwnProfile)
	userEndpoints.UpdateOwnProfile = protected("UpdateOwnProfile")(userEndpoints.UpdateOwnProfile)

	groupEndpoints := group.MakeEndpoints(s)
	groupEndpoints.ListGroups = protected("ListGroups")(groupEndpoints.ListGroups)
	groupEndpoints.CreateGroup = adminOnly("CreateGroup")(groupEndpoints.CreateGroup)
	groupEndpoints.GetGroup = protected("GetGroup")(groupEndpoints.GetGroup)
	groupEndpoints.UpdateGroup = adminOnly("UpdateGroup")(groupEndpoints.UpdateGroup)
	groupEndpoints.DeleteGroup = adminOnly("DeleteGroup")(groupEndpoints.DeleteGroup)
	groupEndpoints.ListGroupMembers = protected("ListGroupMembers")(groupEndpoints.ListGroupMembers)
	groupEndpoints.AddMembership = adminOnly("AddMembership")(groupEndpoints.AddMembership)
	groupEndpoints.RemoveMembership = adminOnly("RemoveMembership")(groupEndpoints.RemoveMembership)
	groupEndpoints.ListUserGroups = protected("ListUserGroups")(groupEndpoints.ListUserGroups)

	notificationEndpoints := notification.MakeEndpoints(s)
	notificationEndpoints.ListNotifications = protected("ListNotifications")(notificationEndpoints.ListNotifications)
	// Everybody signed in has a bell. What it counts and lists is the
	// session's own, so being signed in is the whole of the check.
	notificationEndpoints.ListOwnNotifications = protected("ListOwnNotifications")(notificationEndpoints.ListOwnNotifications)
	notificationEndpoints.CountUnreadNotifications = protected("CountUnreadNotifications")(notificationEndpoints.CountUnreadNotifications)
	notificationEndpoints.MarkAsRead = protected("MarkAsRead")(notificationEndpoints.MarkAsRead)
	notificationEndpoints.MarkAllAsRead = protected("MarkAllAsRead")(notificationEndpoints.MarkAllAsRead)
	notificationEndpoints.DeleteNotification = protected("DeleteNotification")(notificationEndpoints.DeleteNotification)

	// Simulation runs an authored definition and reports which gateway fired and
	// which rule matched — the contents of the model, not just its name. That is
	// the designer's own material, and simulating is an authoring activity, so it
	// sits on the same gate as authoring rather than on plain `protected`.
	//
	// It is also the most expensive endpoint here: each run holds a database
	// transaction for its length. Restricting it to the roles that have a reason
	// to call it is the cheap half of not letting it become an amplifier.
	simulationEndpoints := simulation.MakeEndpoints(s)
	simulationEndpoints.Simulate = designer("Simulate")(simulationEndpoints.Simulate)
	simulationEndpoints.SimulateBatch = designer("SimulateBatch")(simulationEndpoints.SimulateBatch)

	// A process's saved cases are its simulation's own material, on the same
	// gate: reading one shows the variables and answers a case runs with.
	simulationCaseEndpoints := simulationcase.MakeEndpoints(s)
	simulationCaseEndpoints.ListSimulationCases = designer("ListSimulationCases")(simulationCaseEndpoints.ListSimulationCases)
	simulationCaseEndpoints.SaveSimulationCase = designer("SaveSimulationCase")(simulationCaseEndpoints.SaveSimulationCase)
	simulationCaseEndpoints.DeleteSimulationCase = designer("DeleteSimulationCase")(simulationCaseEndpoints.DeleteSimulationCase)

	// A draft is a process being designed: the designer's own material, on
	// the same gate as designing. Not modelChange: saving one changes no model
	// a runtime runs, and deploying it is still gated as a deploy.
	draftEndpoints := definitiondraft.MakeEndpoints(s)
	draftEndpoints.ListDefinitionDrafts = designer("ListDefinitionDrafts")(draftEndpoints.ListDefinitionDrafts)
	draftEndpoints.GetDefinitionDraft = designer("GetDefinitionDraft")(draftEndpoints.GetDefinitionDraft)
	draftEndpoints.SaveDefinitionDraft = designer("SaveDefinitionDraft")(draftEndpoints.SaveDefinitionDraft)
	draftEndpoints.DeleteDefinitionDraft = designer("DeleteDefinitionDraft")(draftEndpoints.DeleteDefinitionDraft)

	// A release changes which models a runtime runs, so every step of one is
	// a model change: a designer's where nothing is protected, a releaser's
	// in production. Reading them is on the same gate — they are the models.
	releaseEndpoints := release.MakeEndpoints(s)
	releaseEndpoints.ListReleases = modelChange("ListReleases")(releaseEndpoints.ListReleases)
	releaseEndpoints.GetRelease = modelChange("GetRelease")(releaseEndpoints.GetRelease)
	releaseEndpoints.CutRelease = modelChange("CutRelease")(releaseEndpoints.CutRelease)
	releaseEndpoints.ImportRelease = modelChange("ImportRelease")(releaseEndpoints.ImportRelease)
	releaseEndpoints.ExportRelease = modelChange("ExportRelease")(releaseEndpoints.ExportRelease)
	releaseEndpoints.ImportReleaseFile = modelChange("ImportReleaseFile")(releaseEndpoints.ImportReleaseFile)
	releaseEndpoints.ReleaseLiveNote = modelChange("ReleaseLiveNote")(releaseEndpoints.ReleaseLiveNote)
	releaseEndpoints.AttachReleaseLiveNote = modelChange("AttachReleaseLiveNote")(releaseEndpoints.AttachReleaseLiveNote)
	releaseEndpoints.ApproveRelease = modelChange("ApproveRelease")(releaseEndpoints.ApproveRelease)
	releaseEndpoints.GoLiveRelease = modelChange("GoLiveRelease")(releaseEndpoints.GoLiveRelease)
	releaseEndpoints.RollBackRelease = modelChange("RollBackRelease")(releaseEndpoints.RollBackRelease)

	// What each role is required for, read from the gates above as the factory
	// built them. Last, so that every one of them is in it: a gate built after
	// this line would be enforced and missing from the legend, which is the
	// drift the legend exists to rule out. role_legend_test.go holds what it
	// serves to this file.
	//
	// protected rather than adminOnly: "what does Designer let me do" is a fair
	// question from anybody signed in, and the answer is the same for everybody
	// — the installation's own gates, with nothing from any organization in it.
	roleEndpoints := role.MakeEndpoints(f.RoleAccess())
	roleEndpoints.ListRoles = protected("ListRoles")(roleEndpoints.ListRoles)

	return Endpoints{
		Collaboration:         collaborationEndpoints,
		Connector:             connectorEndpoints,
		Decision:              decisionEndpoints,
		Webhook:               webhookEndpoints,
		OutgoingWebhook:       outgoingWebhookEndpoints,
		Definition:            definitionEndpoints,
		Environment:           environmentEndpoints,
		Participant:           participantEndpoints,
		Approval:              approvalEndpoints,
		ParticipantSource:     sourceEndpoints,
		People:                peopleEndpoints,
		PlatformUser:          accountEndpoints,
		ExternalTask:          externalTaskEndpoints,
		Incident:              incidentEndpoints,
		Deviation:             deviationEndpoints,
		RetentionHold:         holdEndpoints,
		InboxApp:              inboxAppEndpoints,
		BatchOperation:        batchEndpoints,
		OperationLog:          operationLogEndpoints,
		RetentionPeriod:       periodEndpoints,
		OrganizationRetention: orgRetentionEndpoints,
		Archive:               archiveEndpoints,
		ServerSetting:         serverSettingEndpoints,
		Upgrade:               upgradeEndpoints,
		ServerConnection:      connectionEndpoints,
		Machine:               machineEndpoints,
		PlatformTeam:          teamEndpoints,
		Organization:          organizationEndpoints,
		Process:               processEndpoints,
		Project:               projectEndpoints,
		Setup:                 setupEndpoints,
		Task:                  taskEndpoints,
		User:                  userEndpoints,
		Group:                 groupEndpoints,
		Notification:          notificationEndpoints,
		Simulation:            simulationEndpoints,
		SimulationCase:        simulationCaseEndpoints,
		DefinitionDraft:       draftEndpoints,
		Release:               releaseEndpoints,
		Role:                  roleEndpoints,
	}
}
