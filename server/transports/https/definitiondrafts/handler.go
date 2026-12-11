// Package definitiondrafts exposes the processes being designed on the REST
// surface: the designer's working copy of each, saved before it is deployed.
package definitiondrafts

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	httptransport "github.com/go-kit/kit/transport/http"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/endpoints/definitiondraft"
	"github.com/gsoultan/metis/server/transports/https/common"
)

// maxDraftBodyBytes bounds a save: the largest canvas a draft keeps, and the
// room left for its name, revision and punctuation. The server caps every
// request at the same 2 MiB before it gets here.
const maxDraftBodyBytes = entities.MaxDefinitionDraftBytes + 4<<10

func RegisterHandlers(m *http.ServeMux, eps definitiondraft.Endpoints, options []httptransport.ServerOption) {
	m.Handle("GET /api/v1/projects/{id}/process-drafts", httptransport.NewServer(
		eps.ListDefinitionDrafts, decodeListRequest, common.EncodeResponse, options...,
	))
	m.Handle("GET /api/v1/projects/{id}/process-drafts/{key}", httptransport.NewServer(
		eps.GetDefinitionDraft, decodeGetRequest, common.EncodeResponse, options...,
	))
	m.Handle("PUT /api/v1/projects/{id}/process-drafts/{key}", httptransport.NewServer(
		eps.SaveDefinitionDraft, decodeSaveRequest, common.EncodeResponse, options...,
	))
	m.Handle("DELETE /api/v1/projects/{id}/process-drafts/{key}", httptransport.NewServer(
		eps.DeleteDefinitionDraft, decodeDeleteRequest, common.EncodeResponse, options...,
	))
}

func decodeListRequest(_ context.Context, r *http.Request) (any, error) {
	return definitiondraft.ListDraftsRequest{ProjectID: r.PathValue("id")}, nil
}

func decodeGetRequest(_ context.Context, r *http.Request) (any, error) {
	return definitiondraft.GetDraftRequest{ProjectID: r.PathValue("id"), ProcessKey: r.PathValue("key")}, nil
}

// decodeDeleteRequest reads ?revision=, which is optional: without it the
// draft is discarded whoever saved it last.
func decodeDeleteRequest(_ context.Context, r *http.Request) (any, error) {
	req := definitiondraft.DeleteDraftRequest{ProjectID: r.PathValue("id"), ProcessKey: r.PathValue("key")}
	if raw := r.URL.Query().Get("revision"); raw != "" {
		revision, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || revision < 1 {
			return nil, apierr.Invalidf("revision %q is not a draft's revision", raw)
		}
		req.Revision = revision
	}
	return req, nil
}

// decodeSaveRequest reads one JSON object and refuses fields nobody declared,
// for the reason the simulation endpoint gives: a misspelt "revision" would
// otherwise read as 0 and start a draft over somebody else's.
func decodeSaveRequest(_ context.Context, r *http.Request) (any, error) {
	var req definitiondraft.SaveDraftRequest
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxDraftBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, apierr.Invalidf("this process is larger than a draft keeps (%d KiB)", entities.MaxDefinitionDraftBytes>>10)
		}
		return nil, apierr.Invalidf("this draft could not be read: %v", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, apierr.Invalidf("this draft could not be read: something follows the JSON object")
	}
	req.ProjectID = r.PathValue("id")
	req.ProcessKey = r.PathValue("key")
	return req, nil
}
