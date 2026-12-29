package participant

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-kit/kit/endpoint"
	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services"
	"github.com/gsoultan/metis/server/endpoints/principal"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

// maxSearchLength bounds what the directory search matches against. A name or
// an address is far shorter; without a bound a request can make the database
// match a URL's worth of pattern against every row of the project.
const maxSearchLength = 200

type Endpoints struct {
	ListParticipants        endpoint.Endpoint
	ListParticipantGroups   endpoint.Endpoint
	ImportParticipants      endpoint.Endpoint
	CheckParticipantImport  endpoint.Endpoint
	RemoveParticipant       endpoint.Endpoint
	SetParticipantPassword  endpoint.Endpoint
	ListDirectoryGaps       endpoint.Endpoint
	FillDirectoryGaps       endpoint.Endpoint
	ListStrandedTasks       endpoint.Endpoint
	ListParticipantUses     endpoint.Endpoint
	CleanUpParticipants     endpoint.Endpoint
	ListHeldTasks           endpoint.Endpoint
	SetParticipantActive    endpoint.Endpoint
	SetParticipantGroups    endpoint.Endpoint
	SetParticipantAway      endpoint.Endpoint
	ParticipantManagers     endpoint.Endpoint
	ParticipantReports      endpoint.Endpoint
	ListParticipantDevices  endpoint.Endpoint
	DeviceCounts            endpoint.Endpoint
	RemoveParticipantDevice endpoint.Endpoint
	ListPersonFields        endpoint.Endpoint
	SavePersonField         endpoint.Endpoint
	DeletePersonField       endpoint.Endpoint

	ListOrganizationPersonFields  endpoint.Endpoint
	SaveOrganizationPersonField   endpoint.Endpoint
	DeleteOrganizationPersonField endpoint.Endpoint

	SetParticipantFields endpoint.Endpoint
	PreviewPeopleMatch   endpoint.Endpoint
	GetPeopleScope       endpoint.Endpoint
	SetPeopleScope       endpoint.Endpoint

	ListOrganizationGroups        endpoint.Endpoint
	OrganizationGroupMembers      endpoint.Endpoint
	ChangeOrganizationGroup       endpoint.Endpoint
	CreateOrganizationGroup       endpoint.Endpoint
	DeleteOrganizationGroup       endpoint.Endpoint
	SetOrganizationGroupMember    endpoint.Endpoint
	RemoveOrganizationGroupMember endpoint.Endpoint
	DeleteOrganizationPerson      endpoint.Endpoint
	UnlinkSharedPerson            endpoint.Endpoint
	MergeOrganizationPeople       endpoint.Endpoint
	ListOrganizationPeople        endpoint.Endpoint
	FindDuplicatePeople           endpoint.Endpoint
	SharePerson                   endpoint.Endpoint
	ListPersonShares              endpoint.Endpoint
	AcceptPersonShare             endpoint.Endpoint
	EndPersonShare                endpoint.Endpoint
	ShareUnit                     endpoint.Endpoint
	ListUnitShares                endpoint.Endpoint
	AcceptUnitShare               endpoint.Endpoint
	EndUnitShare                  endpoint.Endpoint
	ListWorkflowRoles             endpoint.Endpoint
	CreateWorkflowRole            endpoint.Endpoint
	ChangeWorkflowRole            endpoint.Endpoint
	DeleteWorkflowRole            endpoint.Endpoint
	SetPersonRoles                endpoint.Endpoint
	ForgetFormerName              endpoint.Endpoint
}

func MakeEndpoints(s services.ServiceFacade) Endpoints {
	return Endpoints{
		ListParticipants:        MakeListParticipantsEndpoint(s),
		ListParticipantGroups:   MakeListParticipantGroupsEndpoint(s),
		ImportParticipants:      MakeImportParticipantsEndpoint(s),
		CheckParticipantImport:  MakeCheckParticipantImportEndpoint(s),
		RemoveParticipant:       MakeRemoveParticipantEndpoint(s),
		SetParticipantPassword:  MakeSetParticipantPasswordEndpoint(s),
		ListDirectoryGaps:       MakeListDirectoryGapsEndpoint(s),
		FillDirectoryGaps:       MakeFillDirectoryGapsEndpoint(s),
		ListStrandedTasks:       MakeListStrandedTasksEndpoint(s),
		ListParticipantUses:     MakeListParticipantUsesEndpoint(s),
		CleanUpParticipants:     MakeCleanUpParticipantsEndpoint(s),
		ListHeldTasks:           MakeListHeldTasksEndpoint(s),
		SetParticipantActive:    MakeSetParticipantActiveEndpoint(s),
		SetParticipantGroups:    MakeSetParticipantGroupsEndpoint(s),
		SetParticipantAway:      MakeSetParticipantAwayEndpoint(s),
		ParticipantManagers:     MakeParticipantChainEndpoint(s, false),
		ParticipantReports:      MakeParticipantChainEndpoint(s, true),
		ListParticipantDevices:  MakeListParticipantDevicesEndpoint(s),
		DeviceCounts:            MakeDeviceCountsEndpoint(s),
		RemoveParticipantDevice: MakeRemoveParticipantDeviceEndpoint(s),
		ListPersonFields:        MakeListPersonFieldsEndpoint(s),
		SavePersonField:         MakeSavePersonFieldEndpoint(s),
		DeletePersonField:       MakeDeletePersonFieldEndpoint(s),

		ListOrganizationPersonFields:  MakeListOrganizationPersonFieldsEndpoint(s),
		SaveOrganizationPersonField:   MakeSaveOrganizationPersonFieldEndpoint(s),
		DeleteOrganizationPersonField: MakeDeleteOrganizationPersonFieldEndpoint(s),

		SetParticipantFields: MakeSetParticipantFieldsEndpoint(s),
		GetPeopleScope:       MakeGetPeopleScopeEndpoint(s),
		SetPeopleScope:       MakeSetPeopleScopeEndpoint(s),

		ListOrganizationGroups:        MakeListOrganizationGroupsEndpoint(s),
		OrganizationGroupMembers:      MakeOrganizationGroupMembersEndpoint(s),
		ChangeOrganizationGroup:       MakeChangeOrganizationGroupEndpoint(s),
		CreateOrganizationGroup:       MakeCreateOrganizationGroupEndpoint(s),
		DeleteOrganizationGroup:       MakeDeleteOrganizationGroupEndpoint(s),
		SetOrganizationGroupMember:    MakeSetOrganizationGroupMemberEndpoint(s),
		RemoveOrganizationGroupMember: MakeRemoveOrganizationGroupMemberEndpoint(s),
		DeleteOrganizationPerson:      MakeDeleteOrganizationPersonEndpoint(s),
		UnlinkSharedPerson:            MakeUnlinkSharedPersonEndpoint(s),
		MergeOrganizationPeople:       MakeMergeOrganizationPeopleEndpoint(s),
		ListOrganizationPeople:        MakeListOrganizationPeopleEndpoint(s),
		FindDuplicatePeople:           MakeFindDuplicatePeopleEndpoint(s),
		SharePerson:                   MakeSharePersonEndpoint(s),
		ListPersonShares:              MakeListPersonSharesEndpoint(s),
		AcceptPersonShare:             MakeAcceptPersonShareEndpoint(s),
		EndPersonShare:                MakeEndPersonShareEndpoint(s),
		ShareUnit:                     MakeShareUnitEndpoint(s),
		ListUnitShares:                MakeListUnitSharesEndpoint(s),
		AcceptUnitShare:               MakeAcceptUnitShareEndpoint(s),
		EndUnitShare:                  MakeEndUnitShareEndpoint(s),
		PreviewPeopleMatch:            MakePreviewPeopleMatchEndpoint(s),
		ListWorkflowRoles:             MakeListWorkflowRolesEndpoint(s),
		CreateWorkflowRole:            MakeCreateWorkflowRoleEndpoint(s),
		ChangeWorkflowRole:            MakeChangeWorkflowRoleEndpoint(s),
		DeleteWorkflowRole:            MakeDeleteWorkflowRoleEndpoint(s),
		SetPersonRoles:                MakeSetPersonRolesEndpoint(s),
		ForgetFormerName:              MakeForgetFormerNameEndpoint(s),
	}
}

func MakeListParticipantsEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ListParticipantsRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ListParticipantsRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return ListParticipantsResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		if req.ExternalID != "" {
			// One person or nobody: an empty list rather than an error, so
			// asking is how a caller learns whether they have been imported.
			person, err := s.FindWorkflowUserByExternalID(ctx, projectID, req.ExternalID)
			if errors.Is(err, apierr.ErrNotFound) {
				return ListParticipantsResponse{Participants: []entities.WorkflowUser{}}, nil
			}
			if err != nil {
				return ListParticipantsResponse{Err: err}, nil
			}
			return ListParticipantsResponse{Participants: redactPeople(ctx, s, projectID, []entities.WorkflowUser{person})}, nil
		}
		if req.Paged() {
			return listParticipantsPage(ctx, s, projectID, req), nil
		}
		people, err := s.ListWorkflowUsers(ctx, projectID, req.Limit)
		return ListParticipantsResponse{Participants: redactPeople(ctx, s, projectID, people), Err: err}, nil
	}
}

// listParticipantsPage answers one page of the directory, with the window the
// server actually served after clamping, so the caller's controls show what
// came back rather than what was asked for.
func listParticipantsPage(ctx context.Context, s services.ServiceFacade, projectID uuid.UUID, req ListParticipantsRequest) ListParticipantsResponse {
	if utf8.RuneCountInString(req.Search) > maxSearchLength {
		return ListParticipantsResponse{Participants: []entities.WorkflowUser{}, Err: apierr.Invalidf("a search is at most %d characters", maxSearchLength)}
	}
	page, err := s.PageWorkflowUsers(ctx, projectID, req.Search, repocontracts.Pagination{Page: req.Page, PageSize: req.PageSize})
	if err != nil {
		return ListParticipantsResponse{Participants: []entities.WorkflowUser{}, Err: err}
	}
	return ListParticipantsResponse{
		Participants: redactPeople(ctx, s, projectID, page.Items),
		Page: &PageInfo{
			Total:    page.Total,
			Page:     page.Page,
			PageSize: page.PageSize,
			HasMore:  page.HasMore(),
		},
	}
}

// MakeListParticipantGroupsEndpoint answers a project's People groups: the
// teams the designer offers a step's task to.
func MakeListParticipantGroupsEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ListParticipantGroupsRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ListParticipantGroupsRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return ListParticipantGroupsResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		groups, err := s.ListWorkflowGroups(ctx, projectID)
		if groups == nil {
			groups = []entities.WorkflowGroup{}
		}
		return ListParticipantGroupsResponse{Groups: groups, Err: err}, nil
	}
}

// MakeImportParticipantsEndpoint reads a directory into a project.
//
// An import is additive: somebody absent from the source is left alone, not
// deactivated. A partial file is far more common than a complete one, and
// deactivating everybody it happened not to mention would take people's work
// away for a reason nobody could see. Removing somebody is a deliberate act.
func MakeImportParticipantsEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ImportParticipantsRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected an ImportParticipantsRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return ImportParticipantsResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}

		if err := refuseHiddenColumns(ctx, s, projectID, req); err != nil {
			return ImportParticipantsResponse{Err: err}, nil
		}
		summary, err := s.ImportDirectory(ctx, projectID, req.directoryImport())
		return ImportParticipantsResponse{
			Created:    summary.Created,
			Updated:    summary.Updated,
			Unchanged:  summary.Unchanged,
			Renamed:    summary.Renamed,
			TasksMoved: summary.TasksMoved,
			Groups:     summary.Groups,
			Linked:     summary.Linked,
			Shared:     summary.Shared,
			Confirm:    summary.Confirm,
			Moved:      summary.Moved,
			Changes:    summary.Changes,
			ChangesCut: summary.ChangesCut,
			Notes:      summary.Notes,
			Problems:   summary.Problems,
			Err:        err,
		}, nil
	}
}

// MakeCheckParticipantImportEndpoint works out what an import would do and
// writes nothing: who is new, who changes, who was renamed in the source, and
// which rows cannot be imported and why.
func MakeCheckParticipantImportEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ImportParticipantsRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected an ImportParticipantsRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return CheckParticipantImportResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		check, err := s.CheckDirectoryImport(ctx, projectID, req.directoryImport())
		return CheckParticipantImportResponse{ImportCheck: check, Err: err}, nil
	}
}

// MakeRemoveParticipantEndpoint takes somebody out of a project's directory.
//
// A removal is reversible: the row is marked rather than destroyed and keeps
// its key, so an import naming them again brings back the same person with
// their group memberships intact. That is what makes this safe to offer beside
// a bulk import — the two are the same act in opposite directions.
func MakeRemoveParticipantEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(RemoveParticipantRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a RemoveParticipantRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return RemoveParticipantResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return RemoveParticipantResponse{Err: apierr.Invalidf("id %q is not a valid identifier: %v", req.ID, err)}, nil
		}
		return RemoveParticipantResponse{Err: s.RemoveWorkflowUser(ctx, projectID, id)}, nil
	}
}

// MakeSetParticipantPasswordEndpoint gives a person a password for the People
// login. The project comes with the request and is checked against the
// person, as a removal's is.
func MakeSetParticipantPasswordEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SetParticipantPasswordRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a SetParticipantPasswordRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return SetParticipantPasswordResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return SetParticipantPasswordResponse{Err: apierr.Invalidf("id %q is not a valid identifier: %v", req.ID, err)}, nil
		}
		return SetParticipantPasswordResponse{Err: s.SetWorkflowUserPassword(ctx, projectID, id, req.Password)}, nil
	}
}

// MakeListDirectoryGapsEndpoint answers the names a project's work uses that
// its People lack: the switch-over report.
func MakeListDirectoryGapsEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ListDirectoryGapsRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ListDirectoryGapsRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return ListDirectoryGapsResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		gaps, err := s.DirectoryGaps(ctx, projectID)
		if gaps == nil {
			gaps = []entities.DirectoryGap{}
		}
		return ListDirectoryGapsResponse{Gaps: gaps, Err: err}, nil
	}
}

// MakeFillDirectoryGapsEndpoint adds the named gaps to the project's People.
func MakeFillDirectoryGapsEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(FillDirectoryGapsRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a FillDirectoryGapsRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return FillDirectoryGapsResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		result, err := s.FillDirectoryGaps(ctx, projectID, req.People, req.Groups)
		return FillDirectoryGapsResponse{Result: result, Err: err}, nil
	}
}

// MakeListStrandedTasksEndpoint answers the project's open tasks nobody can
// act on.
func MakeListStrandedTasksEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ListStrandedTasksRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ListStrandedTasksRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return ListStrandedTasksResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		tasks, err := s.StrandedTasks(ctx, projectID)
		if tasks == nil {
			tasks = []entities.StrandedTask{}
		}
		return ListStrandedTasksResponse{Tasks: tasks, Err: err}, nil
	}
}

// MakeListHeldTasksEndpoint answers the open tasks one person holds.
func MakeListHeldTasksEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ListParticipantHeldTasksRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ListParticipantHeldTasksRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return ListParticipantHeldTasksResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return ListParticipantHeldTasksResponse{Err: apierr.Invalidf("id %q is not a valid identifier: %v", req.ID, err)}, nil
		}
		tasks, err := s.HeldTasks(ctx, projectID, id)
		if tasks == nil {
			tasks = []entities.HeldTask{}
		}
		return ListParticipantHeldTasksResponse{Tasks: tasks, Err: err}, nil
	}
}

// MakeSetParticipantActiveEndpoint deactivates or reactivates a person. The
// tasks it moves are moved as hand-overs by the caller, named from the token.
func MakeSetParticipantActiveEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SetParticipantActiveRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a SetParticipantActiveRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return SetParticipantActiveResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return SetParticipantActiveResponse{Err: apierr.Invalidf("id %q is not a valid identifier: %v", req.ID, err)}, nil
		}
		if req.Active == nil {
			return SetParticipantActiveResponse{Err: apierr.Invalidf("say whether they are to be active: {\"active\": true} or false")}, nil
		}
		actor, err := principal.Username(ctx)
		if err != nil {
			return SetParticipantActiveResponse{Err: err}, nil
		}
		result, err := s.SetParticipantActive(ctx, projectID, id, *req.Active, req.Work, actor)
		return SetParticipantActiveResponse{Result: result, Err: err}, nil
	}
}

// MakeSetParticipantGroupsEndpoint makes a person's teams exactly the ones
// named. A body without a list is refused rather than read as no teams, so a
// malformed request cannot take somebody out of every team.
func MakeSetParticipantGroupsEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SetParticipantGroupsRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a SetParticipantGroupsRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return SetParticipantGroupsResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return SetParticipantGroupsResponse{Err: apierr.Invalidf("id %q is not a valid identifier: %v", req.ID, err)}, nil
		}
		if req.Groups == nil {
			return SetParticipantGroupsResponse{Err: apierr.Invalidf("name the person's teams: {\"groups\": [\"finance\", \"approvers\"]}, or [] for none")}, nil
		}
		if req.Work.Do == "" || req.Work.Do == entities.HeldWorkKeep {
			change, err := s.SetWorkflowUserGroups(ctx, projectID, id, *req.Groups)
			return SetParticipantGroupsResponse{GroupsChange: change, Err: err}, nil
		}
		actor, err := principal.Username(ctx)
		if err != nil {
			return SetParticipantGroupsResponse{Err: err}, nil
		}
		// Asking with no team left checks the plan for the work before the
		// teams change, so a plan that cannot be carried out changes nothing.
		if _, err := s.MoveTeamWork(ctx, projectID, id, nil, req.Work, actor); err != nil {
			return SetParticipantGroupsResponse{Err: err}, nil
		}
		before, err := s.ParticipantTeams(ctx, projectID, id)
		if err != nil {
			return SetParticipantGroupsResponse{Err: err}, nil
		}
		change, err := s.SetWorkflowUserGroups(ctx, projectID, id, *req.Groups)
		if err != nil {
			return SetParticipantGroupsResponse{Err: err}, nil
		}
		moved, err := s.MoveTeamWork(ctx, projectID, id, teamsLeft(before, change.Groups), req.Work, actor)
		return SetParticipantGroupsResponse{GroupsChange: change, TeamWork: &moved, Err: err}, nil
	}
}

// teamsLeft names the teams in before that are not in after, case aside.
func teamsLeft(before, after []string) []string {
	stays := make(map[string]bool, len(after))
	for _, g := range after {
		stays[strings.ToLower(g)] = true
	}
	var left []string
	for _, g := range before {
		if !stays[strings.ToLower(g)] {
			left = append(left, g)
		}
	}
	return left
}

// MakeSetParticipantAwayEndpoint sets, or clears, when a person is away.
func MakeSetParticipantAwayEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SetParticipantAwayRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a SetParticipantAwayRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return SetParticipantAwayResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return SetParticipantAwayResponse{Err: apierr.Invalidf("id %q is not a valid identifier: %v", req.ID, err)}, nil
		}
		return SetParticipantAwayResponse{Err: s.SetWorkflowUserAway(ctx, projectID, id, req.Away)}, nil
	}
}

// MakeParticipantChainEndpoint lists the people above one person (reports
// false) or below them (reports true) by a person field such as reports_to.
// A field whose values the caller may not read is refused: the chain would
// show them.
func MakeParticipantChainEndpoint(s services.ServiceFacade, reports bool) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ParticipantChainRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ParticipantChainRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return ParticipantChainResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return ParticipantChainResponse{Err: apierr.Invalidf("id %q is not a valid identifier: %v", req.ID, err)}, nil
		}
		field := strings.TrimSpace(req.Field)
		if field == "" {
			field = "reports_to"
		}
		if hidden, all := hiddenFields(ctx, s, projectID); all || slices.Contains(hidden, field) {
			return ParticipantChainResponse{Err: apierr.Forbiddenf("you may not read the values of %s", field)}, nil
		}
		if !reports {
			chain, err := s.ManagersOf(ctx, projectID, id, field)
			return ParticipantChainResponse{PeopleChain: chain, Err: err}, nil
		}
		depth := 1
		if raw := strings.TrimSpace(req.Depth); raw == "all" {
			depth = 0
		} else if raw != "" {
			if depth, err = strconv.Atoi(raw); err != nil {
				return ParticipantChainResponse{Err: apierr.Invalidf("depth is a number of levels, or all, not %q", raw)}, nil
			}
		}
		chain, err := s.ReportsOf(ctx, projectID, id, field, depth)
		return ParticipantChainResponse{PeopleChain: chain, Err: err}, nil
	}
}
