package inboxapp

import (
	"time"

	"github.com/gsoultan/metis/server/domains/entities"
)

// CreateRequest is a new inbox app, as an administrator describes it.
type CreateRequest struct {
	Name          string     `json:"name"`
	AllPeople     bool       `json:"all_people"`
	Units         []string   `json:"units,omitzero"`
	IncludeInside bool       `json:"include_inside"`
	CanClaim      bool       `json:"can_claim"`
	CanComplete   bool       `json:"can_complete"`
	ExpiresAt     *time.Time `json:"expires_at,omitzero"`
}

// RotateRequest makes a second key for an app.
type RotateRequest struct {
	ID        string     `json:"-"`
	ExpiresAt *time.Time `json:"expires_at,omitzero"`
}

// IDRequest names one app.
type IDRequest struct {
	ID string
}

// ListRequest asks for the organization's apps.
type ListRequest struct{}

// MadeResponse is an app just made, with its key, shown this once.
type MadeResponse struct {
	App   *entities.InboxApp `json:"app,omitzero"`
	Token string             `json:"token,omitzero"`
	Err   error              `json:"err,omitzero"`
}

func (r MadeResponse) Failed() error { return r.Err }

// ListResponse is the organization's apps, never their keys.
type ListResponse struct {
	Apps []entities.InboxApp `json:"apps"`
	Err  error               `json:"err,omitzero"`
}

func (r ListResponse) Failed() error { return r.Err }

// RevokeResponse says whether the app was revoked.
type RevokeResponse struct {
	Err error `json:"err,omitzero"`
}

func (r RevokeResponse) Failed() error { return r.Err }

// PolicyRequest asks for the organization's rule for its people's own keys.
type PolicyRequest struct{}

// SetPolicyRequest changes it.
type SetPolicyRequest struct {
	KeysOn  bool `json:"keys_on"`
	MaxDays int  `json:"max_days"`
}

// PolicyResponse is the rule as it stands.
type PolicyResponse struct {
	Policy *entities.PersonalKeyPolicy `json:"policy,omitzero"`
	Err    error                       `json:"err,omitzero"`
}

func (r PolicyResponse) Failed() error { return r.Err }
