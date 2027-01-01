// Package operationlog serves the audit log over HTTP.
package operationlog

import (
	"context"
	"mime"
	"net/http"

	httptransport "github.com/go-kit/kit/transport/http"

	"github.com/gsoultan/metis/server/endpoints/operationlog"
	"github.com/gsoultan/metis/server/transports/https/common"
)

func RegisterHandlers(m *http.ServeMux, eps operationlog.Endpoints, options []httptransport.ServerOption) {
	m.Handle("GET /api/v1/audit/operations", httptransport.NewServer(
		eps.ListOperations,
		decodeListRequest,
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/audit/archive", httptransport.NewServer(
		eps.ListArchive,
		func(context.Context, *http.Request) (any, error) { return operationlog.ArchiveListRequest{}, nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/audit/archive/{id}", httptransport.NewServer(
		eps.OpenArchive,
		decodeArchiveRequest,
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/audit/archive/{id}/csv", httptransport.NewServer(
		eps.ArchiveCSV,
		decodeArchiveRequest,
		encodeCSV,
		options...,
	))
}

func decodeArchiveRequest(_ context.Context, r *http.Request) (any, error) {
	return operationlog.ArchiveOpenRequest{ID: r.PathValue("id")}, nil
}

// encodeCSV sends an archived part's entries as a file to save.
func encodeCSV(ctx context.Context, w http.ResponseWriter, response any) error {
	reply, ok := response.(operationlog.ArchiveCSVResponse)
	if !ok || reply.Err != nil {
		return common.EncodeResponse(ctx, w, response)
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": reply.Filename}))
	_, err := w.Write(reply.Body)
	return err
}

func decodeListRequest(_ context.Context, r *http.Request) (any, error) {
	q := r.URL.Query()
	return operationlog.ListRequest{
		Actor:     q.Get("actor"),
		Type:      q.Get("type"),
		ProjectID: q.Get("project"),
		From:      q.Get("from"),
		To:        q.Get("to"),
		Before:    q.Get("before"),
		Limit:     q.Get("limit"),
	}, nil
}
