package participant

import (
	"strings"

	"github.com/gsoultan/metis/server/domains/entities"
)

// ListParticipantsRequest asks for a project's participants.
type ListParticipantsRequest struct {
	ProjectID string `json:"project_id"`
	// Limit is the most to answer with, alphabetically by username; zero means
	// everybody. One is how to ask whether the project has anybody without
	// downloading its whole directory.
	Limit int `json:"limit,omitzero"`
	// ExternalID, when given, answers only the person with that id in the
	// customer's own application: how a caller holding its own user id finds
	// the username Metis assigns work to.
	ExternalID string `json:"external_id,omitzero"`
	// Page, PageSize and Search ask for one page of the directory rather than
	// all of it. Any of them makes the answer a page, with Page in the
	// response; none of them keeps the answer what it always was, everybody,
	// because the designer's picker and a directory sync read the whole list.
	Page     int `json:"page,omitzero"`
	PageSize int `json:"page_size,omitzero"`
	// Search keeps only the people whose username, display name or email
	// contains it, ignoring case.
	Search string `json:"q,omitzero"`
}

// Paged reports whether the caller asked for a page rather than everybody.
func (r ListParticipantsRequest) Paged() bool {
	return r.Page > 0 || r.PageSize > 0 || strings.TrimSpace(r.Search) != ""
}

type ListParticipantsResponse struct {
	Participants []entities.WorkflowUser `json:"participants"`
	// Page describes the window returned, when a page was asked for, so a
	// caller can say "51–100 of 4,000".
	Page *PageInfo `json:"page,omitempty"`
	Err  error     `json:"err,omitzero"`
}

func (r ListParticipantsResponse) Failed() error { return r.Err }

// ListParticipantGroupsRequest asks for a project's People groups.
type ListParticipantGroupsRequest struct {
	ProjectID string `json:"project_id"`
}

type ListParticipantGroupsResponse struct {
	Groups []entities.WorkflowGroup `json:"groups"`
	Err    error                    `json:"err,omitzero"`
}

func (r ListParticipantGroupsResponse) Failed() error { return r.Err }

// ImportParticipantsRequest names where a directory should be read from.
//
// One request for all three sources, because the caller is answering one
// question — where does this list come from — and the reply is the same summary
// whichever they chose. The CSV body arrives separately, as an upload.
type ImportParticipantsRequest struct {
	ProjectID string `json:"project_id"`
	// Kind is csv, http or postgres.
	Kind string `json:"kind"`

	// CSV is the uploaded file's contents, read by the transport.
	CSV []byte `json:"-"`

	// HTTP.
	URL    string `json:"url,omitzero"`
	Method string `json:"method,omitzero"`

	// PostgreSQL. The DSN carries a password, so it is accepted but never
	// returned.
	DSN   string `json:"dsn,omitzero"`
	Query string `json:"query,omitzero"`

	// Headers authenticate an endpoint call: a bearer token, an API key. Used
	// for this request and never returned.
	Headers map[string]string `json:"headers,omitzero"`
	// Mapping names the source's fields the way Metis reads them, keyed by
	// Metis's name: {"username": "login", "external_id": "id"}.
	Mapping map[string]string `json:"mapping,omitzero"`
	// MoveOpenTasks lets a rename carry the open tasks naming the old
	// username over to the new one.
	MoveOpenTasks bool `json:"move_open_tasks,omitzero"`
	// Confirmations answer whether rows a check asked about are the shared
	// people it offered: {"username": "budi.s", "person_id": "…", "same": true}.
	Confirmations []entities.SharedConfirmation `json:"confirmations,omitzero"`
}

// directoryImport is the request as the service takes it.
func (r ImportParticipantsRequest) directoryImport() entities.DirectoryImport {
	return entities.DirectoryImport{
		Kind: r.Kind, CSV: r.CSV,
		URL: r.URL, Method: r.Method, Headers: r.Headers,
		DSN: r.DSN, Query: r.Query,
		Mapping: r.Mapping, MoveOpenTasks: r.MoveOpenTasks,
		Confirmations: r.Confirmations,
	}
}

// ImportParticipantsResponse is the summary, flattened so a caller reads
// created/updated/problems without unwrapping.
type ImportParticipantsResponse struct {
	Created    int                      `json:"created"`
	Updated    int                      `json:"updated"`
	Unchanged  int                      `json:"unchanged"`
	Renamed    int                      `json:"renamed"`
	TasksMoved int                      `json:"tasks_moved"`
	Groups     int                      `json:"groups"`
	Linked     int                      `json:"linked,omitzero"`
	Shared     int                      `json:"shared,omitzero"`
	Confirm    int                      `json:"confirm,omitzero"`
	Moved      int                      `json:"moved,omitzero"`
	Changes    []entities.ImportChange  `json:"changes,omitzero"`
	ChangesCut bool                     `json:"changes_cut,omitzero"`
	Notes      []entities.ImportProblem `json:"notes,omitzero"`
	Problems   []entities.ImportProblem `json:"problems,omitzero"`
	Err        error                    `json:"err,omitzero"`
}

func (r ImportParticipantsResponse) Failed() error { return r.Err }

// CheckParticipantImportResponse is what an import would do.
type CheckParticipantImportResponse struct {
	entities.ImportCheck
	Err error `json:"err,omitzero"`
}

func (r CheckParticipantImportResponse) Failed() error { return r.Err }

// RemoveParticipantRequest names somebody to take out of a project's directory.
//
// The project comes with it rather than being inferred from the id, so the
// service can check the two agree — an id on its own would let somebody who
// manages one project's directory remove a person from another's.
type RemoveParticipantRequest struct {
	ProjectID string `json:"project_id"`
	ID        string `json:"id"`
}

type RemoveParticipantResponse struct {
	Err error `json:"err,omitzero"`
}

func (r RemoveParticipantResponse) Failed() error { return r.Err }

// SetParticipantPasswordRequest names the person by path and project, and
// carries the password in the body, never the address.
type SetParticipantPasswordRequest struct {
	ProjectID string `json:"-"`
	ID        string `json:"-"`
	Password  string `json:"password"`
}

type SetParticipantPasswordResponse struct {
	Err error `json:"err,omitzero"`
}

func (r SetParticipantPasswordResponse) Failed() error { return r.Err }

type ListDirectoryGapsRequest struct {
	ProjectID string `json:"project_id"`
}

type ListDirectoryGapsResponse struct {
	Gaps []entities.DirectoryGap `json:"gaps"`
	Err  error                   `json:"err,omitzero"`
}

func (r ListDirectoryGapsResponse) Failed() error { return r.Err }

// FillDirectoryGapsRequest names the people and groups to add, each one a gap
// the report listed.
type FillDirectoryGapsRequest struct {
	ProjectID string   `json:"project_id"`
	People    []string `json:"people,omitzero"`
	Groups    []string `json:"groups,omitzero"`
}

type FillDirectoryGapsResponse struct {
	Result entities.DirectoryGapImport `json:"result"`
	Err    error                       `json:"err,omitzero"`
}

func (r FillDirectoryGapsResponse) Failed() error { return r.Err }

type ListStrandedTasksRequest struct {
	ProjectID string `json:"project_id"`
}

type ListStrandedTasksResponse struct {
	Tasks []entities.StrandedTask `json:"tasks"`
	Err   error                   `json:"err,omitzero"`
}

func (r ListStrandedTasksResponse) Failed() error { return r.Err }

type ListParticipantHeldTasksRequest struct {
	ProjectID string `json:"project_id"`
	ID        string `json:"id"`
}

type ListParticipantHeldTasksResponse struct {
	Tasks []entities.HeldTask `json:"tasks"`
	Err   error               `json:"err,omitzero"`
}

func (r ListParticipantHeldTasksResponse) Failed() error { return r.Err }

// SetParticipantActiveRequest deactivates or reactivates a person, and says
// what becomes of the open tasks they hold when they are deactivated.
type SetParticipantActiveRequest struct {
	ProjectID string            `json:"-"`
	ID        string            `json:"-"`
	Active    *bool             `json:"active"`
	Work      entities.HeldWork `json:"work"`
}

type SetParticipantActiveResponse struct {
	Result entities.ActivationResult `json:"result"`
	Err    error                     `json:"err,omitzero"`
}

func (r SetParticipantActiveResponse) Failed() error { return r.Err }

// SetParticipantGroupsRequest names every team a person is to be in.
type SetParticipantGroupsRequest struct {
	ProjectID string    `json:"-"`
	ID        string    `json:"-"`
	Groups    *[]string `json:"groups"`
	// Work says what becomes of the open tasks the person holds through a
	// team they are taken out of. Left out, they keep them.
	Work entities.HeldWork `json:"work,omitzero"`
}

type SetParticipantGroupsResponse struct {
	entities.GroupsChange
	// TeamWork is what was done with the tasks held through a team left,
	// when Work asked for something.
	TeamWork *entities.TeamWorkResult `json:"team_work,omitzero"`
	Err      error                    `json:"err,omitzero"`
}

func (r SetParticipantGroupsResponse) Failed() error { return r.Err }

// ParticipantDevicesRequest names one person's devices by project and id, so
// the two are checked to agree.
type ParticipantDevicesRequest struct {
	ProjectID string `json:"-"`
	ID        string `json:"-"`
}

type ParticipantDevicesResponse struct {
	Devices []entities.PersonDevice `json:"devices"`
	Err     error                   `json:"err,omitzero"`
}

func (r ParticipantDevicesResponse) Failed() error { return r.Err }

type DeviceCountsRequest struct {
	ProjectID string `json:"-"`
}

// DeviceCountsResponse maps a participant's id to how many devices they have.
type DeviceCountsResponse struct {
	Counts map[string]int `json:"counts"`
	Err    error          `json:"err,omitzero"`
}

func (r DeviceCountsResponse) Failed() error { return r.Err }

type RemoveParticipantDeviceRequest struct {
	ProjectID string `json:"-"`
	ID        string `json:"-"`
	DeviceID  string `json:"-"`
}

type RemoveParticipantDeviceResponse struct {
	Err error `json:"err,omitzero"`
}

func (r RemoveParticipantDeviceResponse) Failed() error { return r.Err }

// SetParticipantAwayRequest sets, or with away null clears, when a person is
// away.
type SetParticipantAwayRequest struct {
	ProjectID string         `json:"-"`
	ID        string         `json:"-"`
	Away      *entities.Away `json:"away"`
}

type SetParticipantAwayResponse struct {
	Err error `json:"err,omitzero"`
}

func (r SetParticipantAwayResponse) Failed() error { return r.Err }

// ParticipantChainRequest asks for the people above or below one person by a
// person field such as reports_to.
type ParticipantChainRequest struct {
	ProjectID string `json:"-"`
	ID        string `json:"-"`
	Field     string `json:"-"`
	// Depth is for reports: how many levels down, 0 for every one.
	Depth string `json:"-"`
}

type ParticipantChainResponse struct {
	entities.PeopleChain
	Err error `json:"err,omitzero"`
}

func (r ParticipantChainResponse) Failed() error { return r.Err }
