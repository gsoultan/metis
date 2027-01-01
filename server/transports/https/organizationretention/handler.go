package organizationretention

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	httptransport "github.com/go-kit/kit/transport/http"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/endpoints/organizationretention"
	"github.com/gsoultan/metis/server/transports/https/common"
)

// maxBodyBytes bounds a request to set a period: a number and a reason of
// at most 2,000 characters, each at most four bytes.
const maxBodyBytes = 16 << 10

func RegisterHandlers(m *http.ServeMux, eps organizationretention.Endpoints, options []httptransport.ServerOption) {
	m.Handle("GET /api/v1/organization/retention", httptransport.NewServer(
		eps.ListOrganizationRetention,
		func(context.Context, *http.Request) (any, error) { return organizationretention.ListRequest{}, nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("PUT /api/v1/organization/retention/{kind}", httptransport.NewServer(
		eps.SetOrganizationRetention,
		decodeSetRequest,
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/organization/retention/{kind}/history", httptransport.NewServer(
		eps.OrganizationRetentionHistory,
		func(_ context.Context, r *http.Request) (any, error) {
			return organizationretention.HistoryRequest{Kind: r.PathValue("kind")}, nil
		},
		common.EncodeResponse,
		options...,
	))
}

// setBody is the body as sent. Days is kept raw so a body that leaves it out
// is told apart from one that sends null: leaving it out must not return a
// kind to the installation's setting by accident.
type setBody struct {
	Days   json.RawMessage `json:"days"`
	Reason string          `json:"reason"`
}

// decodeSetRequest reads {"days": n, 0 or null, "reason": "..."} and nothing
// else: one JSON object, no other field, nothing after it.
func decodeSetRequest(_ context.Context, r *http.Request) (any, error) {
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, apierr.Invalidf("this request is larger than %d KiB, which is more than a period and a reason need", maxBodyBytes>>10)
		}
		return nil, unreadable(r, err)
	}
	var sent setBody
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&sent); err != nil {
		return nil, unreadable(r, err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, unreadable(r, errors.New("something follows the JSON object"))
	}
	if len(sent.Days) == 0 {
		return nil, apierr.Invalidf(`say how long: "days" is a whole number of days, 0 to keep for ever, or null to follow the installation's setting`)
	}
	req := organizationretention.SetRequest{Kind: r.PathValue("kind"), Reason: sent.Reason}
	if err := json.Unmarshal(sent.Days, &req.Days); err != nil {
		return nil, apierr.Invalidf(`"days" is a whole number of days, 0 to keep for ever, or null to follow the installation's setting`)
	}
	return req, nil
}

// unreadable is the refusal of a body that could not be read, in words
// somebody can act on; why is logged, not told.
func unreadable(r *http.Request, why error) error {
	log.Debug().Err(why).Str("path", r.URL.Path).Msg("A request to set an organization's retention period could not be read")
	return apierr.Invalidf(`this request could not be read: send one JSON object, {"days": 365, "reason": "why"}`)
}
