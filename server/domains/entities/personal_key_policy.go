package entities

import (
	"time"

	"github.com/google/uuid"
)

// DefaultPersonalKeyDays is how long a person's own API key lives at most in
// an organization that never said otherwise.
const DefaultPersonalKeyDays = 30

// PersonalKeyDayChoices are the longest lives an organization can choose for
// its people's own keys.
var PersonalKeyDayChoices = []int{7, 14, 30}

// PersonalKeyPolicy is how an organization lets its people make their own API
// keys. An organization that set nothing has keys on, thirty days at most.
type PersonalKeyPolicy struct {
	OrganizationID uuid.UUID `json:"organization_id"`
	// KeysOn lets people make and use their own keys. Off, every key of the
	// organization's people stops at once, and starts again if it is turned
	// back on before the key's end date.
	KeysOn bool `json:"keys_on"`
	// MaxDays is the longest a key may live, one of PersonalKeyDayChoices.
	MaxDays   int        `json:"max_days"`
	UpdatedBy string     `json:"updated_by,omitzero"`
	UpdatedAt *time.Time `json:"updated_at,omitzero"`
	// CapFrom and CappedAt: keys made before CapFrom stop at CappedAt at the
	// latest. Set when MaxDays is lowered, so the keys already out keep to it.
	CapFrom  *time.Time `json:"-"`
	CappedAt *time.Time `json:"-"`
}

// DefaultPersonalKeyPolicy is the policy of an organization that set none.
func DefaultPersonalKeyPolicy(organization uuid.UUID) PersonalKeyPolicy {
	return PersonalKeyPolicy{OrganizationID: organization, KeysOn: true, MaxDays: DefaultPersonalKeyDays}
}

// EndOf is when a key made at made with the end date ends stops under the
// policy: its own end date, or the cap if it was made before the cap was set
// and the cap comes first.
func (p PersonalKeyPolicy) EndOf(made time.Time, ends *time.Time) *time.Time {
	if p.CapFrom == nil || p.CappedAt == nil || !made.Before(*p.CapFrom) {
		return ends
	}
	if ends == nil || p.CappedAt.Before(*ends) {
		capped := *p.CappedAt
		return &capped
	}
	return ends
}
