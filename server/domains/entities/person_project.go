package entities

import "github.com/google/uuid"

// PersonProject is a project that gives a signed-in person work: their home
// project, another project of their organization that picked them, or a
// project of an organization they are shared with.
type PersonProject struct {
	ID           uuid.UUID       `json:"id"`
	Name         string          `json:"name"`
	Organization OrganizationRef `json:"organization"`
	// Home is the project the person signs in to.
	Home bool `json:"home,omitzero"`
	// Open counts the tasks they hold there or are offered.
	Open int `json:"open"`
	// Email is where that organization's mail to them goes: the address it
	// recorded for them when it is one that shares them, else their own.
	Email string `json:"email,omitzero"`
}

// TaskReason is why a task is in a person's inbox: they were named, or it
// was offered to a unit they hold a position in.
type TaskReason struct {
	// ByName says the task names them: it is theirs, or offered to them by
	// name.
	ByName bool `json:"by_name,omitzero"`
	// Positions are their positions in the units the task is offered to.
	Positions []TaskPosition `json:"positions,omitzero"`
}

// TaskPosition is a position somebody holds in a unit, as their inbox shows
// it beside a task: "Division Finance, Head, Finance Director".
type TaskPosition struct {
	GroupID   uuid.UUID `json:"group_id"`
	GroupName string    `json:"group_name"`
	// Kind is the unit's label: Division, Committee, Board.
	Kind  string `json:"kind,omitzero"`
	Head  bool   `json:"head,omitzero"`
	Title string `json:"title,omitzero"`
}
