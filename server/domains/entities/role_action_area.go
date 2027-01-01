package entities

import "strings"

// The parts of the product a gated action belongs to, as keys the interface
// translates.
const (
	areaProcesses     = "processes"
	areaDecisions     = "decisions"
	areaConnectors    = "connectors"
	areaWebhooks      = "webhooks"
	areaInstances     = "instances"
	areaPeople        = "people"
	areaDirectories   = "directories"
	areaProjects      = "projects"
	areaOrganizations = "organizations"
	areaGroups        = "groups"
	areaAccounts      = "accounts"
	areaPlatform      = "platform"
	areaEnvironments  = "environments"
)

// RoleActionAreas is every area an action can be placed in, in the order a
// legend lists them: building, then running, then administering — the order
// of the navigation.
func RoleActionAreas() []string {
	return []string{
		areaProcesses, areaDecisions, areaConnectors, areaWebhooks,
		areaInstances, areaPeople, areaDirectories,
		areaProjects, areaOrganizations, areaGroups, areaAccounts, areaPlatform, areaEnvironments,
	}
}

// actionNouns places a method in an area by a noun its name carries. The first
// match wins, so a noun comes before any shorter one inside it: a
// ParticipantSource is a directory, not a person, and a PlatformUser is not an
// organization's account.
//
// A method that carries none of them has no area. The wiring test refuses one,
// naming it, so a new gate is placed rather than listed under nothing.
var actionNouns = []struct{ noun, area string }{
	{"PlatformUser", areaPlatform},
	{"PlatformRole", areaPlatform},
	// Who of the platform team was let into the organization: its own record.
	{"PlatformAccess", areaOrganizations},
	// The server's settings are every organization's.
	{"ServerSetting", areaPlatform},
	{"Upgrade", areaPlatform},
	// Which servers this one takes releases from and gives them to.
	{"ServerConnection", areaPlatform},
	{"Machine", areaPlatform},
	{"ParticipantSource", areaDirectories},
	{"Participant", areaPeople},
	// The facts a project keeps about its people, which steps route work by.
	{"PersonField", areaPeople},
	// Which of the organization's people a project can give work to.
	{"PeopleScope", areaPeople},
	// An organization's groups as People shows them, not the groups of accounts.
	{"OrganizationGroup", areaPeople},
	// An organization's People, not its accounts.
	{"OrganizationPeople", areaPeople},
	// The work roles an organization's people hold, which steps route work
	// by; not the roles that grant access.
	{"WorkflowRole", areaPeople},
	{"PersonRoles", areaPeople},
	{"PeopleMatch", areaPeople},
	// The names People and their units had before they were renamed.
	{"FormerName", areaPeople},
	// What a project's People lack before the switch-over, read and filled.
	{"DirectoryGap", areaPeople},
	// The open tasks whose person or group can no longer act, for handing over.
	{"StrandedTask", areaPeople},
	// The keys third-party apps hold to work the organization's people's inboxes.
	{"InboxApp", areaPeople},
	// Whether people may make their own keys, and for how long.
	{"PersonalKeyPolicy", areaPeople},
	{"Connector", areaConnectors},
	{"Environment", areaEnvironments},
	// A release moves a project's models from one environment to the next.
	{"Release", areaEnvironments},
	// An approval line is a process definition written as data; a request on
	// one is an instance, and deciding it is the instance's work.
	{"ApprovalLine", areaProcesses},
	{"Approval", areaInstances},
	{"Definition", areaProcesses},
	{"Script", areaProcesses},
	{"Simulate", areaProcesses},
	{"SimulationCase", areaProcesses},
	{"Decision", areaDecisions},
	// Importing Grule rules makes decision tables, and the process that runs them.
	{"GruleRules", areaDecisions},
	{"Webhook", areaWebhooks},
	{"LegacySignatures", areaWebhooks},
	{"Incident", areaInstances},
	// A request for a second administrator (ApproveDeviationRequest) is about
	// an instance's work, and its name carries no other noun here.
	{"Deviation", areaInstances},
	{"Instance", areaInstances},
	// A batch operation retries or cancels instances.
	{"BatchOperation", areaInstances},
	// The audit log: what people did across the organization.
	{"ListOperations", areaOrganizations},
	// Its older months, archived.
	{"AuditArchive", areaOrganizations},
	// A hold keeps an instance; the project's list of them names no instance.
	{"RetentionHold", areaInstances},
	// A retention period is a process's: how long its finished instances
	// are kept.
	{"RetentionPeriod", areaProcesses},
	// A start schedule is a process's: when it starts by itself.
	{"StartSchedule", areaProcesses},
	{"Signal", areaInstances},
	{"AdHocTask", areaInstances},
	{"Organization", areaOrganizations},
	{"Project", areaProjects},
	{"Membership", areaGroups},
	{"Group", areaGroups},
	{"User", areaAccounts},
	// An account's authenticator app, for two-factor sign-in.
	{"SecondFactor", areaAccounts},
}

func actionArea(method string) string {
	for _, entry := range actionNouns {
		if strings.Contains(method, entry.noun) {
			return entry.area
		}
	}
	return ""
}
