package operationlog

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strconv"
	"time"

	"github.com/go-kit/kit/endpoint"
	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services"
	"github.com/gsoultan/metis/server/endpoints/batchoperation"
	"github.com/gsoultan/metis/server/endpoints/deviation"
)

// ArchiveListRequest asks for the organization's archived parts of the log.
type ArchiveListRequest struct{}

// ArchiveListResponse is every archived part, newest month first.
type ArchiveListResponse struct {
	Parts []entities.AuditArchivePart `json:"parts"`
	Err   error                       `json:"err,omitzero"`
}

func (r ArchiveListResponse) Failed() error { return r.Err }

// ArchiveOpenRequest names one archived part.
type ArchiveOpenRequest struct {
	ID string
}

// ArchivedOperationView is a finished batch operation as it was archived,
// with what came of it on each instance.
type ArchivedOperationView struct {
	batchoperation.OperationView
	Items []batchoperation.ItemView `json:"items"`
}

// ArchiveOpenResponse is one archived part and everything it keeps.
type ArchiveOpenResponse struct {
	Part              entities.AuditArchivePart        `json:"part"`
	Entries           []entities.ArchivedAuditEntry    `json:"entries"`
	BatchOperations   []ArchivedOperationView          `json:"batch_operations"`
	DeviationRequests []deviation.DeviationRequestView `json:"deviation_requests"`
	Err               error                            `json:"err,omitzero"`
}

func (r ArchiveOpenResponse) Failed() error { return r.Err }

// ArchiveCSVResponse is one archived part's entries as CSV.
type ArchiveCSVResponse struct {
	Filename string
	Body     []byte
	Err      error
}

func (r ArchiveCSVResponse) Failed() error { return r.Err }

func makeArchiveListEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, _ any) (any, error) {
		parts, err := s.AuditArchive(ctx)
		if err != nil {
			return ArchiveListResponse{Err: err}, nil
		}
		return ArchiveListResponse{Parts: parts}, nil
	}
}

func makeArchiveOpenEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		part, record, err := openPart(ctx, s, request)
		if err != nil {
			return ArchiveOpenResponse{Err: err}, nil
		}
		response := ArchiveOpenResponse{Part: part, Entries: record.Entries,
			BatchOperations:   make([]ArchivedOperationView, 0, len(record.BatchOperations)),
			DeviationRequests: make([]deviation.DeviationRequestView, 0, len(record.DeviationRequests))}
		if response.Entries == nil {
			response.Entries = []entities.ArchivedAuditEntry{}
		}
		for _, archived := range record.BatchOperations {
			view := ArchivedOperationView{OperationView: batchoperation.ViewOf(archived.Operation),
				Items: make([]batchoperation.ItemView, 0, len(archived.Items))}
			for _, item := range archived.Items {
				view.Items = append(view.Items, batchoperation.ItemViewOf(item))
			}
			response.BatchOperations = append(response.BatchOperations, view)
		}
		for _, request := range record.DeviationRequests {
			response.DeviationRequests = append(response.DeviationRequests, deviation.RequestViewOf(request))
		}
		return response, nil
	}
}

func makeArchiveCSVEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		part, record, err := openPart(ctx, s, request)
		if err != nil {
			return ArchiveCSVResponse{Err: err}, nil
		}
		body, err := entriesCSV(record.Entries)
		if err != nil {
			return ArchiveCSVResponse{Err: err}, nil
		}
		return ArchiveCSVResponse{Body: body,
			Filename: fmt.Sprintf("audit-%s-part-%d.csv", part.Month.Format("2006-01"), part.Part)}, nil
	}
}

func openPart(ctx context.Context, s services.ServiceFacade, request any) (entities.AuditArchivePart, entities.AuditArchiveRecord, error) {
	req, ok := request.(ArchiveOpenRequest)
	if !ok {
		return entities.AuditArchivePart{}, entities.AuditArchiveRecord{}, fmt.Errorf("audit archive: expected an ArchiveOpenRequest, got %T", request)
	}
	id, err := uuid.Parse(req.ID)
	if err != nil {
		return entities.AuditArchivePart{}, entities.AuditArchiveRecord{}, apierr.Invalidf("archived part %q is not a valid identifier", req.ID)
	}
	return s.OpenAuditArchive(ctx, id)
}

// csvHeader is the columns of an archived part's CSV, one entry a row.
var csvHeader = []string{"id", "at", "seq", "actor", "type", "project_id", "instance_id", "node_id", "node_name", "narrative"}

// entriesCSV writes entries as CSV. A cell that a spreadsheet would read as a
// formula is quoted with a leading apostrophe: an entry's words are partly
// what people typed.
func entriesCSV(entries []entities.ArchivedAuditEntry) ([]byte, error) {
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	if err := w.Write(csvHeader); err != nil {
		return nil, err
	}
	for _, entry := range entries {
		narrative := entry.Narrative
		if narrative == "" {
			narrative = entry.Message
		}
		instance := ""
		if entry.InstanceID != uuid.Nil {
			instance = entry.InstanceID.String()
		}
		row := []string{entry.ID.String(), entry.CreatedAt.UTC().Format(time.RFC3339Nano), strconv.FormatInt(entry.Seq, 10),
			entry.Actor, entry.Type, entry.ProjectID.String(), instance, entry.NodeID, entry.NodeName, narrative}
		for i, cell := range row {
			row[i] = cellSafe(cell)
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return out.Bytes(), w.Error()
}

// cellSafe keeps a cell from being read as a formula.
func cellSafe(cell string) string {
	if cell == "" {
		return cell
	}
	switch cell[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + cell
	}
	return cell
}
