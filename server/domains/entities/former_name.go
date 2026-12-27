package entities

// What a former name was the name of.
const (
	// FormerNamePerson is a person's former username.
	FormerNamePerson = "person"
	// FormerNameGroup is a group's former name.
	FormerNameGroup = "group"
)

// A former name is what a person or a group was called before a rename.
//
// A process names people and groups by name, and is not edited when they are
// renamed. So the old name keeps answering for whoever had it: a task offered
// to it is offered to them, and a rule naming it finds them. Nobody else can
// take the name while it does; an administrator who wants it back for
// somebody else forgets it first.
