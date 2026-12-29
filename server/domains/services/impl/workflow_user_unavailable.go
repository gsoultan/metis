package impl

import (
	"context"
	"io"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	servicecontracts "github.com/gsoultan/metis/server/domains/services/contracts"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

// NewUnavailableWorkflowUserService stands in when there is no storm
// connection.
//
// Storm is PostgreSQL-only, so an installation on SQLite, MySQL or SQL Server
// has no participant directory until it moves. Answering with a plain refusal
// that says why is better than either of the alternatives: a nil service panics
// on the first request, and silently returning an empty list would look exactly
// like a project with nobody in it.
func NewUnavailableWorkflowUserService() servicecontracts.WorkflowUserService {
	return unavailableWorkflowUsers{}
}

type unavailableWorkflowUsers struct{}

const unavailableReason = "the participant directory needs PostgreSQL; this installation is on another database engine"

func (unavailableWorkflowUsers) ListWorkflowUsers(context.Context, uuid.UUID, int) ([]entities.WorkflowUser, error) {
	return nil, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) PageWorkflowUsers(_ context.Context, _ uuid.UUID, _ string, page repocontracts.Pagination) (repocontracts.Page[entities.WorkflowUser], error) {
	return repocontracts.NewPage([]entities.WorkflowUser{}, 0, page), apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) FindWorkflowUserByExternalID(context.Context, uuid.UUID, string) (entities.WorkflowUser, error) {
	return entities.WorkflowUser{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ListWorkflowGroups(context.Context, uuid.UUID) ([]entities.WorkflowGroup, error) {
	return nil, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ImportWorkflowUsers(context.Context, uuid.UUID, io.Reader) (entities.ImportSummary, error) {
	return entities.ImportSummary{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) SyncWorkflowUsersFromHTTP(context.Context, uuid.UUID, string, string) (entities.ImportSummary, error) {
	return entities.ImportSummary{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) SyncWorkflowUsersFromPostgres(context.Context, uuid.UUID, string, string) (entities.ImportSummary, error) {
	return entities.ImportSummary{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ImportDirectory(context.Context, uuid.UUID, entities.DirectoryImport) (entities.ImportSummary, error) {
	return entities.ImportSummary{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) CheckDirectoryImport(context.Context, uuid.UUID, entities.DirectoryImport) (entities.ImportCheck, error) {
	return entities.ImportCheck{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) RemoveWorkflowUser(context.Context, uuid.UUID, uuid.UUID) error {
	return apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) SetWorkflowUserPassword(context.Context, uuid.UUID, uuid.UUID, string) error {
	return apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ListPersonFields(context.Context, uuid.UUID) ([]entities.PersonField, error) {
	return nil, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) SavePersonField(context.Context, uuid.UUID, entities.PersonField, string) (entities.PersonField, error) {
	return entities.PersonField{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) DeletePersonField(context.Context, uuid.UUID, string, string) error {
	return apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ListOrganizationPersonFields(context.Context, uuid.UUID) ([]entities.PersonField, error) {
	return nil, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) SaveOrganizationPersonField(context.Context, uuid.UUID, entities.PersonField, string) (entities.PersonField, error) {
	return entities.PersonField{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) DeleteOrganizationPersonField(context.Context, uuid.UUID, string, string) error {
	return apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) SetWorkflowUserFields(context.Context, uuid.UUID, uuid.UUID, map[string]string, string) (map[string]string, error) {
	return nil, apierr.Invalidf("%s", unavailableReason)
}

// StarterOf finds nobody: with no directory, a run records who started it
// and keeps nothing more about them.
func (unavailableWorkflowUsers) StarterOf(context.Context, uuid.UUID, string) (entities.Starter, bool, error) {
	return entities.Starter{}, false, nil
}

func (unavailableWorkflowUsers) SetWorkflowUserGroups(context.Context, uuid.UUID, uuid.UUID, []string) (entities.GroupsChange, error) {
	return entities.GroupsChange{}, apierr.Invalidf("%s", unavailableReason)
}

// MatchPeople refuses: with no directory there is nobody to match.
func (unavailableWorkflowUsers) MatchPeople(context.Context, uuid.UUID, entities.PeopleMatch, entities.MatchRun) (entities.MatchOutcome, error) {
	return entities.MatchOutcome{}, apierr.Invalidf("%s", unavailableReason)
}

// PreviewPeopleMatch refuses: with no directory there is nobody to match.
func (unavailableWorkflowUsers) PreviewPeopleMatch(context.Context, uuid.UUID, entities.PeopleMatch, string, map[string]any) (entities.MatchOutcome, error) {
	return entities.MatchOutcome{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) SetWorkflowUserAway(context.Context, uuid.UUID, uuid.UUID, *entities.Away) error {
	return apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ManagersOf(context.Context, uuid.UUID, uuid.UUID, string) (entities.PeopleChain, error) {
	return entities.PeopleChain{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ReportsOf(context.Context, uuid.UUID, uuid.UUID, string, int) (entities.PeopleChain, error) {
	return entities.PeopleChain{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) PeopleScope(context.Context, uuid.UUID) (entities.PeopleScope, error) {
	return entities.PeopleScope{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) SetPeopleScope(context.Context, uuid.UUID, entities.PeopleScope, bool) (entities.PeopleScopeImpact, error) {
	return entities.PeopleScopeImpact{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ListOrganizationGroups(context.Context, uuid.UUID) ([]entities.OrganizationGroup, error) {
	return nil, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) OrganizationGroupMembers(context.Context, uuid.UUID, uuid.UUID) ([]entities.GroupMember, error) {
	return nil, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ChangeOrganizationGroup(context.Context, uuid.UUID, uuid.UUID, entities.GroupChange) (entities.OrganizationGroup, error) {
	return entities.OrganizationGroup{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) SetOrganizationGroupMember(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, entities.Position) error {
	return apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) RemoveOrganizationGroupMember(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) PageOrganizationPeople(context.Context, uuid.UUID, string, repocontracts.Pagination) (repocontracts.Page[entities.OrganizationPerson], error) {
	return repocontracts.Page[entities.OrganizationPerson]{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) FindDuplicatePeople(context.Context, uuid.UUID) ([]entities.DuplicatePeople, error) {
	return nil, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) DeleteOrganizationPerson(context.Context, uuid.UUID, uuid.UUID) error {
	return apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) CreateOrganizationGroup(context.Context, uuid.UUID, entities.NewGroup) (entities.OrganizationGroup, error) {
	return entities.OrganizationGroup{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) DeleteOrganizationGroup(context.Context, uuid.UUID, uuid.UUID) error {
	return apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) MergeOrganizationPeople(context.Context, uuid.UUID, entities.PeopleMerge, bool) (entities.PeopleMergeResult, error) {
	return entities.PeopleMergeResult{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) SharePerson(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (entities.PersonShare, error) {
	return entities.PersonShare{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ListPersonShares(context.Context, uuid.UUID) (entities.PersonShares, error) {
	return entities.PersonShares{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) AcceptPersonShare(context.Context, uuid.UUID, uuid.UUID) (entities.PersonShare, error) {
	return entities.PersonShare{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) UnlinkSharedPerson(context.Context, uuid.UUID, uuid.UUID) error {
	return apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) EndPersonShare(context.Context, uuid.UUID, uuid.UUID, bool) (entities.ShareEnding, error) {
	return entities.ShareEnding{}, apierr.Invalidf("%s", unavailableReason)
}

// CurrentNames finds no former names: without a directory nobody was
// renamed, and a task names whom its step names.
func (unavailableWorkflowUsers) CurrentNames(context.Context, uuid.UUID, string, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (unavailableWorkflowUsers) ForgetFormerName(context.Context, uuid.UUID, uuid.UUID, string, string) error {
	return apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ShareUnit(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (entities.UnitShare, error) {
	return entities.UnitShare{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ListUnitShares(context.Context, uuid.UUID) (entities.UnitShares, error) {
	return entities.UnitShares{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) AcceptUnitShare(context.Context, uuid.UUID, uuid.UUID) (entities.UnitShare, error) {
	return entities.UnitShare{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) EndUnitShare(context.Context, uuid.UUID, uuid.UUID, bool) (entities.UnitShareEnding, error) {
	return entities.UnitShareEnding{}, apierr.Invalidf("%s", unavailableReason)
}
