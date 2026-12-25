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
}

// PlaceOutcome is what placing one person did: whether they moved unit,
// what changed, and what a person should look at.
type PlaceOutcome struct {
	Username string
	Moved    bool
	Changes  []string
	Notes    []string
}
