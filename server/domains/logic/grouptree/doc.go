// Package grouptree holds the rules for an organization's groups: how they
// nest, who heads them, and which group answers "the starter's department".
//
// Divisions, departments and teams are all groups. Their kind is a label and
// changes nothing here: every kind nests, has members and heads the same way.
//
// The tree is built from rows an administrator wrote, so nothing here trusts
// it to be a tree. Every walk is bounded by MaxDepth and stops at a group it
// has already seen, and a change that would make a loop is refused before it
// is written.
package grouptree
