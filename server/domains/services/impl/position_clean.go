package impl

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
)

// cleanPosition fills a position's part when it is left out, trims its title
// and refuses one that cannot be stored or read: an unknown part, a title too
// long or with control characters, a manager with no id, an end before the
// start.
func cleanPosition(p entities.Position) (entities.Position, error) {
	if p.Role == "" {
		p.Role = entities.GroupRoleMember
	}
	if p.Role != entities.GroupRoleMember && p.Role != entities.GroupRoleHead {
		return p, apierr.Invalidf("role must be %q or %q, not %q", entities.GroupRoleMember, entities.GroupRoleHead, p.Role)
	}
	p.Title = strings.TrimSpace(p.Title)
	if utf8.RuneCountInString(p.Title) > entities.MaxPositionTitleLength {
		return p, apierr.Invalidf("a title is at most %d characters", entities.MaxPositionTitleLength)
	}
	if strings.IndexFunc(p.Title, unicode.IsControl) >= 0 {
		return p, apierr.Invalidf("a title cannot hold control characters")
	}
	if p.ReportsTo != nil && *p.ReportsTo == uuid.Nil {
		return p, apierr.Invalidf("reports_to_id has no id; leave it out for nobody")
	}
	if p.ValidFrom != nil && p.ValidUntil != nil && !p.ValidUntil.After(*p.ValidFrom) {
		return p, apierr.Invalidf("valid_until must be after valid_from")
	}
	return p, nil
}
