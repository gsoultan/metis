// Package migrations brings a database to the schema this release reads and
// writes, and records how far it has come.
//
// The schema is the storm model's. An empty database is created from it. A
// database the GORM releases made, which recorded versions 1 to 49, is
// converted to it once, as version 50: its NULLs become the values GORM read
// them as, its JSON held as text becomes jsonb, and its indexes and keys are
// renamed to the model's. A database part-way through GORM's versions has to
// finish the climb on the last release that still had them, because what each
// did to its rows cannot be repeated here. Changes after that are Migrations,
// numbered on from 50, and written against storm.
package migrations

import (
	"context"
	"sync"

	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/storm/v2"
	"github.com/gsoultan/storm/v2/runtime"
	"github.com/gsoultan/storm/v2/schema"
)

// GORMVersion is the last version the GORM releases recorded.
const GORMVersion = 49

// OldestConvertible is the oldest GORM version the conversion starts from. A
// database at it or later is converted to the model's shape; one before it is
// refused.
//
// Not GORMVersion, because what 43 to 49 did the conversion does again: each
// added a table (simulation cases, batch operations, task links, personal API
// keys, server settings), a nullable column (a job's organization, an audit
// entry's actor) or an index, or made text JSON jsonb (an account's and a
// group's roles). The conversion builds whatever the model declares and the
// database lacks, and makes text JSON jsonb in every column, so a database
// that stopped at any of them ends where one that had all of them does. 42 is
// the floor because it sealed every webhook secret with the encryption key,
// which is work on rows and not a shape the model can describe.
//
// Moving it lower takes that same argument for each version it passes, and a
// test that converts a database stopped there.
const OldestConvertible = 42

// LastGORMRelease is the last release that kept the schema with GORM and
// still applies every version up to GORMVersion.
const LastGORMRelease = "0.6.0"

// ConvertedVersion is the database in the model's shape: converted from
// GORMVersion, or created that way.
const ConvertedVersion = 50

// What schema_migrations records for the two ways a database comes to
// ConvertedVersion.
const (
	createdName   = "created from the storm model"
	convertedName = "converted from GORM's tables to the storm model's"
)

// Migration is one ordered, recorded change to the database after
// ConvertedVersion.
//
// Version must be unique and never reused or renumbered once released: it is
// the identity recorded in schema_migrations, and a database that has applied
// version 51 will never look at a different version 51 again.
//
// Run is given the transaction the change is recorded in, so a change and its
// record commit together or not at all.
type Migration struct {
	Version int64
	Name    string
	Run     func(ctx context.Context, ex runtime.Executor) error
}

var target = sync.OnceValues(func() (*schema.Schema, error) {
	return storm.Build(model.All()...)
})

// Target is the schema every database is brought to: the storm model's.
func Target() (*schema.Schema, error) {
	return target()
}

// Steps is every migration after ConvertedVersion, for every database this
// release reaches: the main one, each environment's, and the one the setup
// wizard configures.
func Steps() []Migration {
	return []Migration{
		{Version: archivedInstancesVersion, Name: "archived instances", Run: addArchivedInstances},
		{Version: environmentProtectedVersion, Name: "protected environments", Run: addEnvironmentProtected},
		{Version: releasesVersion, Name: "releases", Run: addReleases},
		{Version: releaseApprovalVersion, Name: "release approval", Run: addReleaseApproval},
		{Version: personDevicesVersion, Name: "person devices", Run: addPersonDevices},
		{Version: startSchedulesVersion, Name: "start schedules", Run: addStartSchedules},
		{Version: userSecondFactorsVersion, Name: "user second factors", Run: addUserSecondFactors},
		{Version: startSchedulePauseVersion, Name: "start schedule pause", Run: addStartSchedulePause},
		{Version: releaseLiveNoteVersion, Name: "release live note", Run: addReleaseLiveNote},
		{Version: serverConnectionsVersion, Name: "server connections", Run: addServerConnections},
		{Version: releaseDeliveriesVersion, Name: "release deliveries", Run: addReleaseDeliveries},
		{Version: machinesVersion, Name: "machines", Run: addMachines},
		{Version: machineJoinsVersion, Name: "machine joins", Run: addMachineJoins},
		{Version: participantExternalIDVersion, Name: "participant external id", Run: addParticipantExternalID},
		{Version: machineRoleChangeVersion, Name: "machine role change", Run: addMachineRoleChange},
		{Version: platformTeamVersion, Name: "platform team", Run: addPlatformTeam},
		{Version: organizationSuspensionVersion, Name: "organization suspension", Run: addOrganizationSuspension},
		{Version: platformAssignmentsVersion, Name: "platform assignments", Run: addPlatformAssignments},
		{Version: definitionDraftsVersion, Name: "definition drafts", Run: addDefinitionDrafts},
		{Version: personFieldsVersion, Name: "person fields", Run: addPersonFields},
		{Version: personFieldVisibilityVersion, Name: "person field visibility", Run: addPersonFieldVisibility},
		{Version: participantAwayVersion, Name: "participant away", Run: addParticipantAway},
		{Version: organizationPeopleVersion, Name: "organization people", Run: addOrganizationPeople},
		{Version: organizationGroupsVersion, Name: "organization groups", Run: addOrganizationGroups},
		{Version: personMergeVersion, Name: "person merge", Run: addPersonMerge},
		{Version: personSharesVersion, Name: "person shares", Run: addPersonShares},
		{Version: positionsAndRolesVersion, Name: "positions and roles", Run: addPositionsAndRoles},
		{Version: directoryPlacementVersion, Name: "directory placement", Run: addDirectoryPlacement},
		{Version: organizationPersonFieldsVersion, Name: "organization person fields", Run: addOrganizationPersonFields},
		{Version: personShareExternalIDVersion, Name: "person share external id", Run: addPersonShareExternalID},
		{Version: personShareFieldsVersion, Name: "person share fields", Run: addPersonShareFields},
		{Version: formerNamesVersion, Name: "former names", Run: addFormerNames},
		{Version: inboxAppsVersion, Name: "inbox apps", Run: addInboxApps},
		{Version: personalKeyPoliciesVersion, Name: "short-lived personal keys", Run: addPersonalKeyPolicies},
		{Version: unitSharesVersion, Name: "unit shares", Run: addUnitShares},
		{Version: personShareLinkVersion, Name: "person share link", Run: addPersonShareLink},
		{Version: notificationSweepVersion, Name: "notification sweep", Run: addNotificationSweep},
		{Version: organizationRetentionVersion, Name: "organization retention", Run: addOrganizationRetention},
		{Version: archivedAuditPartsVersion, Name: "archived audit parts", Run: addArchivedAuditParts},
	}
}
