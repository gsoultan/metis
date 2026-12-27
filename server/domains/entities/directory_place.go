package entities

// DirectoryPlace is where a directory says one person sits: the unit, title
// and manager of their position, and the roles they hold. Only what the
// source's mapping names is set; the rest is left as it is.
type DirectoryPlace struct {
	Username string
	// Placed says the mapping names the unit. Unit empty then means the
	// directory puts the person in no unit, and the position it gave before
	// is ended.
	Placed    bool
	Unit      string
	Title     string
	ReportsTo string
	// RolesSet says the mapping names the roles. Roles empty then takes away
	// every role the directory gave before.
	RolesSet bool
	Roles    []string
	// Also are the person's other positions, when the directory gives
	// several: Unit, Title and ReportsTo are the main one, these the rest.
	// A position the directory gave before and names in none of them ends.
	Also []DirectoryPosition
}

// DirectoryPosition is one more position a directory gives somebody.
type DirectoryPosition struct {
	Unit      string
	Title     string
	ReportsTo string
}

// PlaceOutcome is what placing one person did: whether they moved unit,
// what changed, and what a person should look at.
type PlaceOutcome struct {
	Username string
	Moved    bool
	Changes  []string
	Notes    []string
}
