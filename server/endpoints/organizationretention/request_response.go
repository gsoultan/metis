package organizationretention

import (
	"time"

	"github.com/gsoultan/metis/server/domains/entities"
)

// SetRequest changes one kind's period for the signed-in organization.
type SetRequest struct {
	// Kind is taken from the address, never the body.
	Kind string `json:"-"`
	// Days is the period, 0 to keep for ever, or nil for the installation's
	// setting. The handler refuses a body that does not say which.
	Days   *int   `json:"days"`
	Reason string `json:"reason"`
}

// SetResponse is the change recorded.
type SetResponse struct {
	Change *ChangeView `json:"change,omitzero"`
	Err    error       `json:"err,omitzero"`
}

func (r SetResponse) Failed() error { return r.Err }

// ListRequest names nothing: the organization is the caller's.
type ListRequest struct{}

// ListResponse is every kind's period.
type ListResponse struct {
	Settings []SettingView `json:"settings"`
	Err      error         `json:"err,omitzero"`
}

func (r ListResponse) Failed() error { return r.Err }

// HistoryRequest names a kind.
type HistoryRequest struct {
	Kind string `json:"-"`
}

// HistoryResponse is one kind's changes, newest first.
type HistoryResponse struct {
	Changes []ChangeView `json:"changes"`
	Err     error        `json:"err,omitzero"`
}

func (r HistoryResponse) Failed() error { return r.Err }

// ChangeView is a change as the API shows it. Days is null when the change
// returned the kind to the installation's setting, and 0 when it keeps the
// data for ever.
type ChangeView struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	Days        *int      `json:"days"`
	EffectiveAt time.Time `json:"effective_at"`
	Reason      string    `json:"reason"`
	SetBy       string    `json:"set_by"`
	SetAt       time.Time `json:"set_at"`
}

// SettingView is one kind's period: the organization's change in force (null
// when the installation's applies), a newer one waiting for its time, the
// installation's period and the shortest the organization may set.
type SettingView struct {
	Kind             string      `json:"kind"`
	InForce          *ChangeView `json:"in_force"`
	Waiting          *ChangeView `json:"waiting"`
	InstallationDays int         `json:"installation_days"`
	FloorDays        int         `json:"floor_days"`
}

// ChangeViewOf maps a change to its view.
func ChangeViewOf(change entities.OrganizationRetention) ChangeView {
	return ChangeView{
		ID:          change.ID.String(),
		Kind:        string(change.Kind),
		Days:        change.Days,
		EffectiveAt: change.EffectiveAt,
		Reason:      change.Reason,
		SetBy:       change.SetBy,
		SetAt:       change.CreatedAt,
	}
}

func changeViewOrNil(change *entities.OrganizationRetention) *ChangeView {
	if change == nil {
		return nil
	}
	view := ChangeViewOf(*change)
	return &view
}

func settingViewOf(setting entities.RetentionSetting) SettingView {
	return SettingView{
		Kind:             string(setting.Kind),
		InForce:          changeViewOrNil(setting.InForce),
		Waiting:          changeViewOrNil(setting.Waiting),
		InstallationDays: setting.InstallationDays,
		FloorDays:        setting.FloorDays,
	}
}
