package impl

import (
	"context"
	"fmt"
	"io"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"golang.org/x/crypto/bcrypt"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/userimport"
	servicecontracts "github.com/gsoultan/metis/server/domains/services/contracts"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

type workflowUserService struct {
	participants repocontracts.WorkflowUserRepository
	// fields and directory are nil on a service built without
	// WithPersonFields: it then keeps no person fields, and refuses to.
	fields    repocontracts.PersonFieldRepository
	directory repocontracts.PeopleDirectoryRepository
	// scopes is nil on a service built without WithPeopleScopes: every
	// project then keeps its own people, and changing that is refused.
	scopes repocontracts.ProjectPeopleScopeRepository
	// groups is nil on a service built without WithOrganizationGroups: an
	// organization's groups are then not managed here.
	groups repocontracts.OrganizationGroupRepository
	// shares is nil on a service built without WithPersonShares: people are
	// then not shared with other organizations.
	shares repocontracts.PersonShareRepository
	// unitShares is nil on a service built without WithUnitShares: units
	// are then not shared with other organizations.
	unitShares repocontracts.UnitShareRepository
	// roles is nil on a service built without WithWorkflowRoles: roles are
	// then not kept, and making one is refused.
	roles repocontracts.WorkflowRoleRepository
	// placement is nil on a service built without WithDirectoryPlacement:
	// an import or sync then leaves where people sit as it is.
	placement repocontracts.DirectoryPlacementRepository
	// formerNames is nil on a service built without WithFormerNames: a
	// renamed person's or unit's old name then reaches nobody.
	formerNames repocontracts.FormerNameRepository
	// links is nil on a service built without WithSharedPersonLinks: an
	// import then matches nobody shared from another organization, and the
	// repository links a row of a shared person's username on its own.
	links repocontracts.SharedPersonLinkRepository
}

// WorkflowUserOption configures the participant service.
type WorkflowUserOption func(*workflowUserService)

// WithPersonFields gives the service the fields a project keeps about its
// people, and the directory it reads a starter's teams from.
func WithPersonFields(fields repocontracts.PersonFieldRepository, directory repocontracts.PeopleDirectoryRepository) WorkflowUserOption {
	return func(s *workflowUserService) { s.fields, s.directory = fields, directory }
}

// WithPeopleScopes gives the service the setting that says which of an
// organization's people each project can give work to.
func WithPeopleScopes(scopes repocontracts.ProjectPeopleScopeRepository) WorkflowUserOption {
	return func(s *workflowUserService) { s.scopes = scopes }
}

// WithOrganizationGroups gives the service how an organization's groups
// nest and who leads them.
func WithOrganizationGroups(groups repocontracts.OrganizationGroupRepository) WorkflowUserOption {
	return func(s *workflowUserService) { s.groups = groups }
}

// WithPersonShares gives the service the people one organization shares
// with another.
func WithPersonShares(shares repocontracts.PersonShareRepository) WorkflowUserOption {
	return func(s *workflowUserService) { s.shares = shares }
}

// WithWorkflowRoles gives the service the roles an organization's people
// can be given work as.
func WithWorkflowRoles(roles repocontracts.WorkflowRoleRepository) WorkflowUserOption {
	return func(s *workflowUserService) { s.roles = roles }
}

// WithDirectoryPlacement lets an import or sync put people in the unit,
// title, manager and roles their source names.
func WithDirectoryPlacement(placement repocontracts.DirectoryPlacementRepository) WorkflowUserOption {
	return func(s *workflowUserService) { s.placement = placement }
}

// WithUnitShares gives the service the units one organization shares with
// another.
func WithUnitShares(shares repocontracts.UnitShareRepository) WorkflowUserOption {
	return func(s *workflowUserService) { s.unitShares = shares }
}

// WithSharedPersonLinks lets an import match its rows to the people other
// organizations share with the project's organization.
func WithSharedPersonLinks(links repocontracts.SharedPersonLinkRepository) WorkflowUserOption {
	return func(s *workflowUserService) { s.links = links }
}

// NewWorkflowUserService returns the service that manages participants.
func NewWorkflowUserService(participants repocontracts.WorkflowUserRepository, options ...WorkflowUserOption) servicecontracts.WorkflowUserService {
	s := &workflowUserService{participants: participants}
	for _, option := range options {
		option(s)
	}
	return s
}

func (s *workflowUserService) ListWorkflowUsers(ctx context.Context, projectID uuid.UUID, limit int) ([]entities.WorkflowUser, error) {
	if projectID == uuid.Nil {
		return nil, apierr.Invalidf("a project is required")
	}
	people, err := s.participants.ListByProject(ctx, projectID, limit)
	if err != nil {
		return nil, err
	}
	if err := s.withGroupNames(ctx, projectID, people); err != nil {
		return nil, err
	}
	return people, nil
}

func (s *workflowUserService) PageWorkflowUsers(ctx context.Context, projectID uuid.UUID, search string, page repocontracts.Pagination) (repocontracts.Page[entities.WorkflowUser], error) {
	if projectID == uuid.Nil {
		return repocontracts.NewPage([]entities.WorkflowUser{}, 0, page), apierr.Invalidf("a project is required")
	}
	result, err := s.participants.ListByProjectPaged(ctx, projectID, search, page)
	if err != nil {
		return result, err
	}
	if err := s.withGroupNames(ctx, projectID, result.Items); err != nil {
		return repocontracts.NewPage([]entities.WorkflowUser{}, 0, page), err
	}
	return result, nil
}

func (s *workflowUserService) FindWorkflowUserByExternalID(ctx context.Context, projectID uuid.UUID, externalID string) (entities.WorkflowUser, error) {
	if projectID == uuid.Nil {
		return entities.WorkflowUser{}, apierr.Invalidf("a project is required")
	}
	if externalID == "" {
		return entities.WorkflowUser{}, apierr.Invalidf("an external ID is required")
	}
	return s.participants.GetByExternalID(ctx, projectID, externalID)
}

func (s *workflowUserService) ListWorkflowGroups(ctx context.Context, projectID uuid.UUID) ([]entities.WorkflowGroup, error) {
	if projectID == uuid.Nil {
		return nil, apierr.Invalidf("a project is required")
	}
	return s.participants.ListGroups(ctx, projectID)
}

// ImportWorkflowUsers reads a CSV of participants into a project.
func (s *workflowUserService) ImportWorkflowUsers(ctx context.Context, projectID uuid.UUID, csv io.Reader) (entities.ImportSummary, error) {
	body, err := io.ReadAll(csv)
	if err != nil {
		return entities.ImportSummary{}, apierr.Invalidf("could not read the file: %v", err)
	}
	return s.ImportDirectory(ctx, projectID, entities.DirectoryImport{Kind: "csv", CSV: body})
}

// SyncWorkflowUsersFromHTTP reads a directory from a JSON endpoint.
func (s *workflowUserService) SyncWorkflowUsersFromHTTP(ctx context.Context, projectID uuid.UUID, url, method string) (entities.ImportSummary, error) {
	return s.ImportDirectory(ctx, projectID, entities.DirectoryImport{Kind: "http", URL: url, Method: method})
}

// SyncWorkflowUsersFromPostgres reads a directory from a query against another
// database. See sourceFor for who may.
func (s *workflowUserService) SyncWorkflowUsersFromPostgres(ctx context.Context, projectID uuid.UUID, dsn, query string) (entities.ImportSummary, error) {
	return s.ImportDirectory(ctx, projectID, entities.DirectoryImport{Kind: "postgres", DSN: dsn, Query: query})
}

// joinGroups puts a participant in the groups their row named, creating any the
// project does not have yet.
//
// Importing a directory that mentions a team should not fail because nobody
// created the team first — the file is the statement of what the teams are.
func (s *workflowUserService) joinGroups(
	ctx context.Context,
	projectID uuid.UUID,
	row userimport.Row,
	groups map[string]uuid.UUID,
	summary *entities.ImportSummary,
) error {
	if len(row.Groups) == 0 {
		return nil
	}
	participant, err := s.participants.GetByUsername(ctx, projectID, row.Username)
	if err != nil {
		return err
	}
	return s.joinGroupsOf(ctx, projectID, participant.ID, row.Groups, groups, summary)
}

// joinGroupsOf puts one person in the groups a row names, making the groups
// the project does not have yet.
func (s *workflowUserService) joinGroupsOf(
	ctx context.Context,
	projectID, personID uuid.UUID,
	names []string,
	groups map[string]uuid.UUID,
	summary *entities.ImportSummary,
) error {
	for _, name := range names {
		groupID, known := groups[name]
		if !known {
			group, created, err := s.participants.EnsureGroup(ctx, projectID, name)
			if err != nil {
				return err
			}
			if created {
				summary.Groups++
			}
			groupID = group.ID
			groups[name] = groupID
		}
		if err := s.participants.AddToGroup(ctx, personID, groupID); err != nil {
			return err
		}
	}
	return nil
}

func problemsFrom(problems []userimport.Problem) []entities.ImportProblem {
	if len(problems) == 0 {
		return nil
	}
	out := make([]entities.ImportProblem, 0, len(problems))
	for _, p := range problems {
		out = append(out, entities.ImportProblem{Line: p.Line, Username: p.Username, Reason: p.Reason})
	}
	return out
}

// reasonFor keeps a storage failure readable in a per-row report without
// leaking the query that produced it.
func reasonFor(err error) string {
	return fmt.Sprintf("could not be saved: %v", err)
}

// WorkflowUserServiceFor narrows the public service back to the concrete one.
//
// The syncer needs the write half, which is deliberately not on the contract —
// fetching a directory is not something a caller should be able to ask for row
// by row. Exported so a test can wire the same graph the composition root does.
func WorkflowUserServiceFor(svc servicecontracts.WorkflowUserService) *workflowUserService {
	concrete, ok := svc.(*workflowUserService)
	if !ok {
		// Loudly, because the alternative is what happened the first time this
		// was written: a nil receiver handed to the syncer, which does not fail
		// where it was created but much later, inside the write path, as a
		// hang with no error attached to it.
		panic(fmt.Sprintf("WorkflowUserServiceFor: expected the concrete service, got %T", svc))
	}
	return concrete
}

// RemoveWorkflowUser takes somebody out of a project's directory.
//
// The project is checked against the participant rather than trusted from the
// path: the id alone would let a caller who can manage one project's directory
// remove somebody from another's, and the reply would look identical either way.
// A person other projects also reach stays theirs: only this project lets go.
func (s *workflowUserService) RemoveWorkflowUser(ctx context.Context, projectID, id uuid.UUID) error {
	if projectID == uuid.Nil {
		return apierr.Invalidf("a project is required")
	}
	if id == uuid.Nil {
		return apierr.Invalidf("a participant is required")
	}

	return s.participants.RemoveFromProject(ctx, projectID, id)
}

// SetWorkflowUserPassword gives a person a password for the People login.
//
// A person has no other way to get one: an import carries names, never
// passwords. The new one ends every People session they had, as any password
// change does, and the change is logged with who made it. The password is not.
// The rules for it are a User's: long enough to replace one, short enough for
// bcrypt to read whole.
func (s *workflowUserService) SetWorkflowUserPassword(ctx context.Context, projectID, id uuid.UUID, password string) error {
	if projectID == uuid.Nil {
		return apierr.Invalidf("a project is required")
	}
	if id == uuid.Nil {
		return apierr.Invalidf("a participant is required")
	}
	if err := checkNewPassword(password); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("could not hash the new password: %w", err)
	}
	if err := s.participants.SetPassword(ctx, projectID, id, string(hash)); err != nil {
		return err
	}
	by := ""
	if caller := signedIn(ctx); caller != nil {
		by = caller.Username
	}
	log.Info().
		Str("project_id", projectID.String()).
		Str("participant_id", id.String()).
		Str("set_by", by).
		Msg("A person's password for the People login was set; their earlier sessions have ended")
	return nil
}
