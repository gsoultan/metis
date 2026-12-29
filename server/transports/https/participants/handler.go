package participants

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/go-kit/kit/endpoint"
	httptransport "github.com/go-kit/kit/transport/http"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/endpoints/participant"
	"github.com/gsoultan/metis/server/transports/https/common"
	"github.com/rs/zerolog/log"
)

// maxUploadBytes bounds a directory upload.
//
// The body is caller-supplied and read into memory. Ten megabytes is far past
// any real directory — the import itself refuses past ten thousand rows — and
// small enough that an upload cannot exhaust the server by being large.
const maxUploadBytes = 10 << 20

func RegisterHandlers(m *http.ServeMux, eps participant.Endpoints, options []httptransport.ServerOption) {
	registerRoleHandlers(m, eps, options)
	m.Handle("GET /api/v1/participants", httptransport.NewServer(
		eps.ListParticipants,
		decodeListParticipantsRequest,
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/participant-groups", httptransport.NewServer(
		eps.ListParticipantGroups,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.ListParticipantGroupsRequest{ProjectID: r.URL.Query().Get("project_id")}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("POST /api/v1/participants/import", httptransport.NewServer(
		eps.ImportParticipants,
		decodeImportParticipantsRequest,
		common.EncodeResponse,
		options...,
	))
	// The same body as an import, so whatever can be imported can be checked
	// first. A longer pattern than the import's, and ServeMux matches the most
	// specific, so the two never both match a request.
	m.Handle("POST /api/v1/participants/import/check", httptransport.NewServer(
		eps.CheckParticipantImport,
		decodeImportParticipantsRequest,
		common.EncodeResponse,
		options...,
	))
	// DELETE rather than another POST under /participants/, and no conflict with
	// the import route above: ServeMux matches on method as well as path, and
	// the two patterns never both match a request.
	m.Handle("DELETE /api/v1/participants/{id}", httptransport.NewServer(
		eps.RemoveParticipant,
		decodeRemoveParticipantRequest,
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/participants/gaps", httptransport.NewServer(
		eps.ListDirectoryGaps,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.ListDirectoryGapsRequest{ProjectID: r.URL.Query().Get("project_id")}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/participants/stranded-tasks", httptransport.NewServer(
		eps.ListStrandedTasks,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.ListStrandedTasksRequest{ProjectID: r.URL.Query().Get("project_id")}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("POST /api/v1/participants/gaps/fill", httptransport.NewServer(
		eps.FillDirectoryGaps,
		func(_ context.Context, r *http.Request) (any, error) {
			var req participant.FillDirectoryGapsRequest
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
				return nil, apierr.Invalidf("the body must be JSON naming the people and groups to add: %v", err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	// What still needs each person, and cleaning up the ones nothing needs.
	m.Handle("GET /api/v1/participants/uses", httptransport.NewServer(
		eps.ListParticipantUses,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.ListParticipantUsesRequest{ProjectID: r.URL.Query().Get("project_id")}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("POST /api/v1/participants/clean-up", httptransport.NewServer(
		eps.CleanUpParticipants,
		func(_ context.Context, r *http.Request) (any, error) {
			var req participant.CleanUpParticipantsRequest
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON like {"project_id": "…", "ids": ["…"]}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/participants/{id}/held-tasks", httptransport.NewServer(
		eps.ListHeldTasks,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.ListParticipantHeldTasksRequest{ProjectID: r.URL.Query().Get("project_id"), ID: r.PathValue("id")}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("PUT /api/v1/participants/{id}/active", httptransport.NewServer(
		eps.SetParticipantActive,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.SetParticipantActiveRequest{ProjectID: r.URL.Query().Get("project_id"), ID: r.PathValue("id")}
			if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
				return nil, apierr.Invalidf("the body must be JSON saying whether they are active, and what becomes of their open tasks: %v", err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	orgGroup := func(r *http.Request) participant.OrganizationGroupRequest {
		return participant.OrganizationGroupRequest{
			OrganizationID: r.PathValue("id"), GroupID: r.PathValue("group"), PersonID: r.PathValue("person"),
		}
	}
	m.Handle("GET /api/v1/organizations/{id}/people-groups", httptransport.NewServer(
		eps.ListOrganizationGroups,
		func(_ context.Context, r *http.Request) (any, error) { return orgGroup(r), nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/organizations/{id}/people", httptransport.NewServer(
		eps.ListOrganizationPeople,
		func(_ context.Context, r *http.Request) (any, error) {
			page, pageSize := common.PageParams(r)
			return participant.ListOrganizationPeopleRequest{
				OrganizationGroupRequest: orgGroup(r), Search: r.URL.Query().Get("q"), Page: page, PageSize: pageSize,
			}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/organizations/{id}/people/duplicates", httptransport.NewServer(
		eps.FindDuplicatePeople,
		func(_ context.Context, r *http.Request) (any, error) { return orgGroup(r), nil },
		common.EncodeResponse,
		options...,
	))
	// With ?dry_run=true it says what the merge would do and makes none of
	// it, so the merge can be shown before it is made.
	m.Handle("POST /api/v1/organizations/{id}/people/merge", httptransport.NewServer(
		eps.MergeOrganizationPeople,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.MergeOrganizationPeopleRequest{OrganizationGroupRequest: orgGroup(r), DryRun: r.URL.Query().Get("dry_run") == "true"}
			if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req.PeopleMerge); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON like {"keep": "…", "merge": ["…"]}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	// Sharing a person with another organization. The other organization
	// accepts before they appear there; either side ends it, and DELETE with
	// ?dry_run=true says what ending it would take.
	m.Handle("POST /api/v1/organizations/{id}/people/{person}/shares", httptransport.NewServer(
		eps.SharePerson,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.SharePersonRequest{OrganizationGroupRequest: orgGroup(r)}
			if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON like {"organization_id": "…"}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/organizations/{id}/people-shares", httptransport.NewServer(
		eps.ListPersonShares,
		func(_ context.Context, r *http.Request) (any, error) { return orgGroup(r), nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("POST /api/v1/organizations/{id}/people-shares/{share}/accept", httptransport.NewServer(
		eps.AcceptPersonShare,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.PersonShareRequest{OrganizationGroupRequest: orgGroup(r), ShareID: r.PathValue("share")}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("DELETE /api/v1/organizations/{id}/people-shares/{share}", httptransport.NewServer(
		eps.EndPersonShare,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.PersonShareRequest{
				OrganizationGroupRequest: orgGroup(r), ShareID: r.PathValue("share"), DryRun: r.URL.Query().Get("dry_run") == "true",
			}, nil
		},
		common.EncodeResponse,
		options...,
	))
	// Sharing a whole unit with another organization. Once accepted,
	// everybody in the unit and the units inside it is shared, and stays
	// shared while they are in it.
	m.Handle("POST /api/v1/organizations/{id}/people-groups/{group}/shares", httptransport.NewServer(
		eps.ShareUnit,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.ShareUnitRequest{OrganizationGroupRequest: orgGroup(r)}
			if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON like {"organization_id": "…"}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/organizations/{id}/unit-shares", httptransport.NewServer(
		eps.ListUnitShares,
		func(_ context.Context, r *http.Request) (any, error) { return orgGroup(r), nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("POST /api/v1/organizations/{id}/unit-shares/{share}/accept", httptransport.NewServer(
		eps.AcceptUnitShare,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.PersonShareRequest{OrganizationGroupRequest: orgGroup(r), ShareID: r.PathValue("share")}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("DELETE /api/v1/organizations/{id}/unit-shares/{share}", httptransport.NewServer(
		eps.EndUnitShare,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.PersonShareRequest{
				OrganizationGroupRequest: orgGroup(r), ShareID: r.PathValue("share"), DryRun: r.URL.Query().Get("dry_run") == "true",
			}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("DELETE /api/v1/organizations/{id}/people/{person}", httptransport.NewServer(
		eps.DeleteOrganizationPerson,
		func(_ context.Context, r *http.Request) (any, error) { return orgGroup(r), nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("DELETE /api/v1/organizations/{id}/people/{person}/link", httptransport.NewServer(
		eps.UnlinkSharedPerson,
		func(_ context.Context, r *http.Request) (any, error) { return orgGroup(r), nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/organizations/{id}/people-groups/{group}/members", httptransport.NewServer(
		eps.OrganizationGroupMembers,
		func(_ context.Context, r *http.Request) (any, error) { return orgGroup(r), nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("POST /api/v1/organizations/{id}/people-groups", httptransport.NewServer(
		eps.CreateOrganizationGroup,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.CreateOrganizationGroupRequest{OrganizationGroupRequest: orgGroup(r)}
			if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req.NewGroup); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON like {"name": "Sales", "kind": "Department", "parent_id": "…"}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("DELETE /api/v1/organizations/{id}/people-groups/{group}", httptransport.NewServer(
		eps.DeleteOrganizationGroup,
		func(_ context.Context, r *http.Request) (any, error) { return orgGroup(r), nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("PATCH /api/v1/organizations/{id}/people-groups/{group}", httptransport.NewServer(
		eps.ChangeOrganizationGroup,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.ChangeOrganizationGroupRequest{OrganizationGroupRequest: orgGroup(r)}
			if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req.GroupChange); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON like {"name": "Sales"}, {"kind": "Department"}, {"parent_id": "…"} or {"to_top": true}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	// A former name is a path segment, escaped as one: a name may hold a
	// slash.
	forgetFormerName := func(kind string) func(context.Context, *http.Request) (any, error) {
		return func(_ context.Context, r *http.Request) (any, error) {
			return participant.ForgetFormerNameRequest{OrganizationGroupRequest: orgGroup(r), Kind: kind, Name: r.PathValue("name")}, nil
		}
	}
	m.Handle("DELETE /api/v1/organizations/{id}/people-groups/{group}/former-names/{name}", httptransport.NewServer(
		eps.ForgetFormerName, forgetFormerName(entities.FormerNameGroup), common.EncodeResponse, options...,
	))
	m.Handle("DELETE /api/v1/organizations/{id}/people/{person}/former-names/{name}", httptransport.NewServer(
		eps.ForgetFormerName, forgetFormerName(entities.FormerNamePerson), common.EncodeResponse, options...,
	))
	m.Handle("PUT /api/v1/organizations/{id}/people-groups/{group}/members/{person}", httptransport.NewServer(
		eps.SetOrganizationGroupMember,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.SetOrganizationGroupMemberRequest{OrganizationGroupRequest: orgGroup(r)}
			if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON like {"role": "head", "main": true, "title": "Payables Lead", "reports_to_id": "…"}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("DELETE /api/v1/organizations/{id}/people-groups/{group}/members/{person}", httptransport.NewServer(
		eps.RemoveOrganizationGroupMember,
		func(_ context.Context, r *http.Request) (any, error) { return orgGroup(r), nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/participants/scope", httptransport.NewServer(
		eps.GetPeopleScope,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.GetPeopleScopeRequest{ProjectID: r.URL.Query().Get("project_id")}, nil
		},
		common.EncodeResponse,
		options...,
	))
	// PUT with ?dry_run=true says what the change would do and makes none of
	// it, so the page can show who would be left out before anyone confirms.
	m.Handle("PUT /api/v1/participants/scope", httptransport.NewServer(
		eps.SetPeopleScope,
		func(_ context.Context, r *http.Request) (any, error) {
			q := r.URL.Query()
			req := participant.SetPeopleScopeRequest{ProjectID: q.Get("project_id"), DryRun: q.Get("dry_run") == "true"}
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON like {"mode": "units", "units": ["…"], "people": []}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("PUT /api/v1/participants/{id}/groups", httptransport.NewServer(
		eps.SetParticipantGroups,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.SetParticipantGroupsRequest{ProjectID: r.URL.Query().Get("project_id"), ID: r.PathValue("id")}
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
				return nil, apierr.Invalidf("the body must be JSON naming the person's teams, like {\"groups\": [\"finance\"]}: %v", err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	for path, ep := range map[string]endpoint.Endpoint{
		"GET /api/v1/participants/{id}/managers": eps.ParticipantManagers,
		"GET /api/v1/participants/{id}/reports":  eps.ParticipantReports,
	} {
		m.Handle(path, httptransport.NewServer(
			ep,
			func(_ context.Context, r *http.Request) (any, error) {
				q := r.URL.Query()
				return participant.ParticipantChainRequest{
					ProjectID: q.Get("project_id"), ID: r.PathValue("id"), Field: q.Get("field"), Depth: q.Get("depth"),
				}, nil
			},
			common.EncodeResponse,
			options...,
		))
	}
	m.Handle("PUT /api/v1/participants/{id}/away", httptransport.NewServer(
		eps.SetParticipantAway,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.SetParticipantAwayRequest{ProjectID: r.URL.Query().Get("project_id"), ID: r.PathValue("id")}
			if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON like {"away": {"until": "2027-01-10T00:00:00Z", "note": "leave"}}, or {"away": null}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	registerDeviceHandlers(m, eps, options)
	registerFieldHandlers(m, eps, options)
	m.Handle("PUT /api/v1/participants/{id}/password", httptransport.NewServer(
		eps.SetParticipantPassword,
		decodeSetParticipantPasswordRequest,
		common.EncodeResponse,
		options...,
	))
}

// decodeRemoveParticipantRequest takes the person from the path and the project
// from the query, so the service can check the two agree.
func decodeRemoveParticipantRequest(_ context.Context, r *http.Request) (any, error) {
	return participant.RemoveParticipantRequest{
		ProjectID: r.URL.Query().Get("project_id"),
		ID:        r.PathValue("id"),
	}, nil
}

// decodeSetParticipantPasswordRequest takes the person from the path, the
// project from the query and the password from the body.
func decodeSetParticipantPasswordRequest(_ context.Context, r *http.Request) (any, error) {
	req := participant.SetParticipantPasswordRequest{
		ProjectID: r.URL.Query().Get("project_id"),
		ID:        r.PathValue("id"),
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		return nil, apierr.Invalidf("the body must be JSON with a password: %v", err)
	}
	return req, nil
}

func decodeListParticipantsRequest(_ context.Context, r *http.Request) (any, error) {
	page, pageSize := common.PageParams(r)
	return participant.ListParticipantsRequest{
		ProjectID:  r.URL.Query().Get("project_id"),
		Limit:      common.LimitParam(r),
		ExternalID: r.URL.Query().Get("external_id"),
		Page:       page,
		PageSize:   pageSize,
		Search:     r.URL.Query().Get("q"),
	}, nil
}

// decodeImportParticipantsRequest reads either an uploaded file or a described
// remote source.
//
// The content type decides, because a file has to arrive as multipart and the
// other two are naturally JSON. One route rather than two: the caller is
// answering one question, and splitting it would mean two ways to say "import"
// that return the same thing.
func decodeImportParticipantsRequest(_ context.Context, r *http.Request) (any, error) {
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return decodeUpload(r)
	}

	var req participant.ImportParticipantsRequest
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxUploadBytes)).Decode(&req); err != nil {
		return nil, err
	}
	return req, nil
}

func decodeUpload(r *http.Request) (any, error) {
	// MaxBytesReader first, because ParseMultipartForm's argument is only the
	// in-memory budget: everything past it spills to temporary files, so the
	// call alone bounds memory and not the upload. Without this an unbounded
	// body fills the disk instead of the heap, which is the same denial of
	// service wearing a different hat.
	r.Body = http.MaxBytesReader(nil, r.Body, maxUploadBytes)
	// #nosec G120 -- the body is bounded by MaxBytesReader on the line above.
	// gosec matches the call rather than the bound, so it reports this either
	// way; the annotation is here so the finding does not read as unreviewed.
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		return nil, fmt.Errorf("could not read the upload: %w", err)
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		return nil, fmt.Errorf("no file was uploaded: %w", err)
	}
	defer func() {
		// Logged rather than discarded: ParseMultipartForm spills a large
		// upload to a temporary file, and one that will not close is a file
		// handle this process keeps for every import somebody runs.
		if err := file.Close(); err != nil {
			log.Warn().Err(err).Msg("Could not close an uploaded participant directory")
		}
	}()

	// Bounded again at the read: ParseMultipartForm spills past its limit to
	// disk rather than refusing, so the limit above is not by itself a bound on
	// what this reads into memory.
	body, err := common.ReadLimited(file, maxUploadBytes)
	if err != nil {
		return nil, err
	}
	req := participant.ImportParticipantsRequest{
		ProjectID:     r.FormValue("project_id"),
		Kind:          "csv",
		CSV:           body,
		MoveOpenTasks: r.FormValue("move_open_tasks") == "true",
	}
	// The mapping rides along as a JSON field of the form, since a file has
	// to arrive as multipart.
	if raw := r.FormValue("mapping"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &req.Mapping); err != nil {
			return nil, apierr.Invalidf("the mapping is not a JSON object of field names: %v", err)
		}
	}
	// So do the answers to "is this one of the people shared with you?".
	if raw := r.FormValue("confirmations"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &req.Confirmations); err != nil {
			return nil, apierr.Invalidf("the confirmations are not a JSON list of {username, person_id, same}: %v", err)
		}
	}
	return req, nil
}
