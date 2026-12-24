package model

import "github.com/gsoultan/storm/v2"

// WorkflowRole is what somebody can be given work as, whatever unit they sit
// in: Approver, Buyer, Invoice checker.
//
// It is not a permission. Holding a role grants nothing in Metis; it is only
// something a step can match people on, the way it matches a unit. What a
// platform account may do stays PlatformRole's job.
type WorkflowRole struct {
	storm.Model

	// Organization is whose role it is. Every project of the organization
	// reads the same roles, as it reads the same units.
	Organization Organization

	// Name is what a step's rule names. Unique within the organization.
	Name        string
	Description *string

	Holders []WorkflowUserRole
}

func (r *WorkflowRole) Schema(t *storm.Table) {
	t.Col(&r.Organization).OnDelete(storm.Cascade)
	t.Col(&r.Name).Size(maxRoleName)
	t.Col(&r.Description).Size(maxRoleDescription)
	t.Index(&r.Organization, &r.Name).Unique().Named("ux_workflow_roles_organization_name")
}

const (
	// maxRoleName is the longest name a role takes.
	maxRoleName = 80
	// maxRoleDescription is the longest description a role takes.
	maxRoleDescription = 500
)
