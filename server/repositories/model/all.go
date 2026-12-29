package model

// All is every table, in the order the generator should see them.
//
// A list rather than discovery-by-package, because adding a struct to this
// directory is not the same act as adding a table: the payload shapes that live
// inside jsonb columns — FlowNode, Token, DecisionRule and the rest — are
// structs here too, and must not become tables.
func All() []any {
	return []any{
		// Identity and configuration. These belong to the main database: who
		// may sign in, what they own, and where each runtime lives.
		&Organization{},
		&User{},
		&UserOrganization{},
		&UserProject{},
		&Group{},
		&Membership{},
		&Project{},
		&Environment{},

		// Who administers the installation, and what they may do. Platform
		// accounts are a different population from the people named in
		// processes: see PlatformUser for why they are not one table.
		&PlatformUser{},
		&PlatformRole{},
		&PlatformRoleAssignment{},
		// The owner and super administrators who run the installation, above
		// every organization.
		&PlatformTeamMember{},
		&PlatformAssignment{},

		// The connector catalogue is definitional and lives with the platform;
		// a ConnectorInstance is per project, and so per runtime.
		&Connector{},
		&ConnectorManifest{},
		&ConnectorInstance{},

		// Authored models: what a project has deployed.
		&ProcessDefinition{},
		&ProcessDefinitionRelease{},
		&DecisionDefinition{},
		&DecisionRelease{},
		&Form{},
		&Deployment{},
		&Resource{},

		// Who a process can assign work to. These live with the runtime, so a
		// project's environments each have their own participants.
		&WorkflowUser{},
		&WorkflowGroup{},
		&WorkflowGroupMembership{},
		// What people can be given work as, across units.
		&WorkflowRole{},
		&WorkflowUserRole{},
		&ParticipantSource{},
		// What a project keeps about its people: department, location, grade.
		&PersonField{},
		&ProjectPeopleScope{},
		&ProjectPeopleGroup{},
		&ProjectPeopleMember{},
		// Units one organization shares with another.
		&UnitShare{},
		// People another organization shares with this one.
		&PersonShare{},
		// The names people and groups had before they were renamed.
		&FormerName{},

		// The runtime: what is actually executing, and what it produced.
		&ProcessInstance{},
		&Task{},
		&Job{},
		&Incident{},
		&Subscription{},
		&ExternalTask{},
		// Who has been fetching it.
		&ExternalTaskWorker{},
		&AuditEntry{},
		&VariableSnapshot{},
		&CompensatableActivity{},
		&ServiceCall{},
		// What was done to an instance that its process did not decide.
		&InstanceDeviation{},
		// Requests waiting for a second administrator.
		&DeviationRequest{},
		// Instances kept out of the retention sweep.
		&RetentionHold{},
		&RetentionPeriod{},
		&OrganizationRetention{},
		&ArchivedAuditPart{},
		// Finished instances the retention sweep moved out of the tables above.
		&ArchivedInstance{},
		// Saved simulation test cases, per process.
		&SimulationCase{},
		// Processes being designed, saved before they are deployed.
		&DefinitionDraft{},
		// Sets of versions promoted together from one environment to the next.
		&Release{},
		// The servers releases are taken from and given to, the one-time codes
		// they connect with, the key this one signs its releases with, and the
		// releases sent to each.
		&ServerConnection{},
		&ConnectionCode{},
		&ServerSigningKey{},
		&ReleaseDelivery{},
		&Machine{},
		&MachineJoin{},
		// One-use links that let a person act on a task without signing in.
		&TaskLink{},
		&PersonAPIKey{},
		// Keys an organization gives third-party apps to act on people's
		// inboxes for them.
		&InboxApp{},
		&PersonalKeyPolicy{},
		// Phones and browsers People registered for push.
		&PersonDevice{},
		// Staff accounts' authenticator apps, for the second factor.
		&UserSecondFactor{},
		// How far each process's scheduled starts have got.
		&StartSchedule{},
		// What administrators set on the Settings page, and who set it.
		&InstallationSetting{},
		// Acts asked for on many instances at once, and what came of each.
		&BatchOperation{},
		&BatchOperationItem{},

		// The inbound surface and the machinery underneath it.
		&Webhook{},
		&WebhookDelivery{},
		// The outbound surface: where a project's events are posted, and the
		// queue they are posted from.
		&OutgoingWebhook{},
		&OutgoingWebhookDelivery{},
		&Notification{},
		&IdempotencyRecord{},
		&SharedCounter{},
		&BroadcastEvent{},

		// Which migrations this database has had.
		&SchemaMigration{},
	}
}
