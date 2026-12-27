package userimport

import (
	"fmt"
	"slices"
	"strings"
)

// The fields that say where a person sits: their unit, title and manager,
// and their roles. Read only when a mapping names them. A source's own
// "title" or "department" means whatever it means there, and reading it
// unasked would move everybody on the next sync after an upgrade.
const (
	ColumnUnit      = "unit"
	ColumnTitle     = "title"
	ColumnReportsTo = "reports_to"
	ColumnRoles     = "roles"
)

// placeColumns are the fields of a person's place, in the order a person
// reads them.
var placeColumns = []string{ColumnUnit, ColumnTitle, ColumnReportsTo, ColumnRoles}

// Bounds on a place, as the columns they land in have them.
const (
	maxUnitName  = 255
	maxTitle     = 120
	maxRoles     = 50
	maxRoleName  = 80
	maxReportsTo = 255
)

func isPlaceColumn(metis string) bool { return slices.Contains(placeColumns, metis) }

// Place is where a row says its person sits. Placed and RolesSet say which
// of it the source gave: what it did not give is left as it is.
type Place struct {
	Placed    bool
	Unit      string
	Title     string
	ReportsTo string
	RolesSet  bool
	Roles     []string
	// Also are the person's other positions, when the source lists them
	// once per position. Unit, Title and ReportsTo are the main one.
	Also []Position
}

// Position is one more position a source gives somebody: a unit, their
// title there and who they report to in it.
type Position struct {
	Unit      string
	Title     string
	ReportsTo string
}

// placeOf reads a record's place, refusing one that would not fit.
func placeOf(record Record) (Place, string) {
	var place Place
	unit, hasUnit := record.Fields[ColumnUnit]
	title, hasTitle := record.Fields[ColumnTitle]
	manager, hasManager := record.Fields[ColumnReportsTo]
	place.Placed = hasUnit
	place.Unit, place.Title, place.ReportsTo = strings.TrimSpace(unit), strings.TrimSpace(title), strings.TrimSpace(manager)
	switch {
	case len(place.Unit) > maxUnitName:
		return place, fmt.Sprintf("the unit is longer than %d characters", maxUnitName)
	case len(place.Title) > maxTitle:
		return place, fmt.Sprintf("the title is longer than %d characters", maxTitle)
	case len(place.ReportsTo) > maxReportsTo:
		return place, fmt.Sprintf("the manager's username is longer than %d characters", maxReportsTo)
	case !hasUnit && (hasTitle || hasManager):
		return place, "the source gives a title or manager but no unit to hold them; map the unit too"
	}
	roles, hasRoles := record.Fields[ColumnRoles]
	place.RolesSet = hasRoles
	place.Roles = readGroups(roles)
	if len(place.Roles) > maxRoles {
		return place, fmt.Sprintf("more than %d roles", maxRoles)
	}
	for _, role := range place.Roles {
		if len(role) > maxRoleName {
			return place, fmt.Sprintf("the role %q is longer than %d characters", role, maxRoleName)
		}
	}
	return place, ""
}
