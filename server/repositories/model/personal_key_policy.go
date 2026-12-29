package model

import (
	"time"

	"github.com/gsoultan/storm/v2"
)

// PersonalKeyPolicy is how an organization lets its people make their own API
// keys: at all, and for how long at most. An organization with no row keeps
// the defaults: keys on, thirty days at most.
//
// CappedAt and CapFrom record the last time the longest life was shortened:
// a key made before CapFrom stops at CappedAt if it would have lived longer,
// so lowering the limit reaches the keys already out, and not only new ones.
type PersonalKeyPolicy struct {
	storm.Model

	Organization Organization

	KeysOff   bool
	MaxDays   int
	UpdatedBy string
	CapFrom   *time.Time
	CappedAt  *time.Time
}

func (p *PersonalKeyPolicy) Schema(t *storm.Table) {
	t.Name("personal_key_policies")
	t.Col(&p.UpdatedBy).Size(255)
	t.Index(&p.Organization).Unique().Named("ux_personal_key_policies_organization_id")
}
