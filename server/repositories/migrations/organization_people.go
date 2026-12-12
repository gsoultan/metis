package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// organizationPeopleVersion is the first step of moving People from the
// project to the organization: the columns and tables, filled from what each
// project holds today. Nothing reads them yet, so no behaviour changes.
//
// 75 rather than the next free number: 72 to 74 are taken by work on the
// same tables in flight at the same time, and versions are applied by whether
// they are recorded, not by order of arrival.
const organizationPeopleVersion = 75

// organizationPeopleDDL adds, in the shape the model declares:
//
//   - organization_id on workflow_users, workflow_groups, person_fields and
//     participant_sources, filled from each row's project;
//   - parent_id and kind on workflow_groups, so groups nest and say what they
//     are;
//   - role and main on workflow_group_memberships, so a group has heads and a
//     person in several groups has one that answers "their department";
//   - project_people_scopes, _groups and _members: which of its
//     organization's people a project can give work to.
//
// Every project is given the scope it has today: picked, with exactly the
// people it holds. This release still reads and writes people by project, as
// does a replica of the release before, so the new columns are nullable or
// have a default; the step that moves reads to the organization fills what
// was written in between, the same way this one does, before it makes them
// required.
//
// A constraint is looked for on its own table, not by name alone: another
// schema in the same database has constraints of the same names.
//
// The waits on locks are bounded, as in person_fields, so a long transaction
// holding one of these tables fails the upgrade with a clear error instead of
// queueing every request behind it.
const organizationPeopleDDL = `
DO $$ BEGIN
SET LOCAL lock_timeout = '2s';

ALTER TABLE "workflow_users" ADD COLUMN IF NOT EXISTS "organization_id" uuid;
ALTER TABLE "workflow_groups" ADD COLUMN IF NOT EXISTS "organization_id" uuid;
ALTER TABLE "workflow_groups" ADD COLUMN IF NOT EXISTS "parent_id" uuid;
ALTER TABLE "workflow_groups" ADD COLUMN IF NOT EXISTS "kind" varchar(40);
ALTER TABLE "workflow_group_memberships" ADD COLUMN IF NOT EXISTS "role" varchar(16) DEFAULT 'member'::character varying NOT NULL;
ALTER TABLE "workflow_group_memberships" ADD COLUMN IF NOT EXISTS "main" boolean DEFAULT false NOT NULL;
ALTER TABLE "person_fields" ADD COLUMN IF NOT EXISTS "organization_id" uuid;
ALTER TABLE "participant_sources" ADD COLUMN IF NOT EXISTS "organization_id" uuid;

IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_workflow_users_organization_id'
               AND conrelid = 'workflow_users'::regclass) THEN
ALTER TABLE "workflow_users" ADD CONSTRAINT "fk_workflow_users_organization_id" FOREIGN KEY ("organization_id") REFERENCES "organizations" ("id") ON DELETE CASCADE;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_workflow_groups_organization_id'
               AND conrelid = 'workflow_groups'::regclass) THEN
ALTER TABLE "workflow_groups" ADD CONSTRAINT "fk_workflow_groups_organization_id" FOREIGN KEY ("organization_id") REFERENCES "organizations" ("id") ON DELETE CASCADE;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_workflow_groups_parent_id'
               AND conrelid = 'workflow_groups'::regclass) THEN
ALTER TABLE "workflow_groups" ADD CONSTRAINT "fk_workflow_groups_parent_id" FOREIGN KEY ("parent_id") REFERENCES "workflow_groups" ("id") ON DELETE SET NULL;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_person_fields_organization_id'
               AND conrelid = 'person_fields'::regclass) THEN
ALTER TABLE "person_fields" ADD CONSTRAINT "fk_person_fields_organization_id" FOREIGN KEY ("organization_id") REFERENCES "organizations" ("id") ON DELETE CASCADE;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_participant_sources_organization_id'
               AND conrelid = 'participant_sources'::regclass) THEN
ALTER TABLE "participant_sources" ADD CONSTRAINT "fk_participant_sources_organization_id" FOREIGN KEY ("organization_id") REFERENCES "organizations" ("id") ON DELETE CASCADE;
END IF;

CREATE INDEX IF NOT EXISTS "ix_workflow_users_organization_id" ON "workflow_users" ("organization_id");
CREATE INDEX IF NOT EXISTS "ix_workflow_groups_organization_id" ON "workflow_groups" ("organization_id");
CREATE INDEX IF NOT EXISTS "ix_workflow_groups_parent_id" ON "workflow_groups" ("parent_id");
CREATE INDEX IF NOT EXISTS "ix_person_fields_organization_id" ON "person_fields" ("organization_id");
CREATE INDEX IF NOT EXISTS "ix_participant_sources_organization_id" ON "participant_sources" ("organization_id");

IF to_regclass('project_people_scopes') IS NULL THEN
CREATE TABLE "project_people_scopes" (
    "project_id" uuid NOT NULL,
    "mode" varchar(16) NOT NULL,
    PRIMARY KEY ("project_id")
);
ALTER TABLE "project_people_scopes" ADD CONSTRAINT "fk_project_people_scopes_project_id" FOREIGN KEY ("project_id") REFERENCES "projects" ("id") ON DELETE CASCADE;
END IF;
IF to_regclass('project_people_groups') IS NULL THEN
CREATE TABLE "project_people_groups" (
    "project_id" uuid NOT NULL,
    "workflow_group_id" uuid NOT NULL,
    PRIMARY KEY ("project_id", "workflow_group_id")
);
ALTER TABLE "project_people_groups" ADD CONSTRAINT "fk_project_people_groups_project_id" FOREIGN KEY ("project_id") REFERENCES "projects" ("id") ON DELETE CASCADE;
ALTER TABLE "project_people_groups" ADD CONSTRAINT "fk_project_people_groups_workflow_group_id" FOREIGN KEY ("workflow_group_id") REFERENCES "workflow_groups" ("id") ON DELETE CASCADE;
CREATE INDEX "ix_project_people_groups_workflow_group_id" ON "project_people_groups" ("workflow_group_id");
END IF;
IF to_regclass('project_people_members') IS NULL THEN
CREATE TABLE "project_people_members" (
    "project_id" uuid NOT NULL,
    "workflow_user_id" uuid NOT NULL,
    PRIMARY KEY ("project_id", "workflow_user_id")
);
ALTER TABLE "project_people_members" ADD CONSTRAINT "fk_project_people_members_project_id" FOREIGN KEY ("project_id") REFERENCES "projects" ("id") ON DELETE CASCADE;
ALTER TABLE "project_people_members" ADD CONSTRAINT "fk_project_people_members_workflow_user_id" FOREIGN KEY ("workflow_user_id") REFERENCES "workflow_users" ("id") ON DELETE CASCADE;
CREATE INDEX "ix_project_people_members_workflow_user_id" ON "project_people_members" ("workflow_user_id");
END IF;
END $$;
`

// organizationPeopleBackfill fills what the DDL added from each row's
// project. Every statement only fills what is missing, so running it again
// changes nothing, and the step that moves reads to the organization runs it
// once more for the rows an older replica wrote in between.
//
// Removed people are not put on a project's list: they are not among the
// people a project can give work to today, and an import that reinstates one
// puts them back.
const organizationPeopleBackfill = `
UPDATE "workflow_users" w SET "organization_id" = p."organization_id"
  FROM "projects" p WHERE p."id" = w."project_id" AND w."organization_id" IS NULL;
UPDATE "workflow_groups" g SET "organization_id" = p."organization_id"
  FROM "projects" p WHERE p."id" = g."project_id" AND g."organization_id" IS NULL;
UPDATE "person_fields" f SET "organization_id" = p."organization_id"
  FROM "projects" p WHERE p."id" = f."project_id" AND f."organization_id" IS NULL;
UPDATE "participant_sources" s SET "organization_id" = p."organization_id"
  FROM "projects" p WHERE p."id" = s."project_id" AND s."organization_id" IS NULL;
INSERT INTO "project_people_scopes" ("project_id", "mode")
  SELECT "id", 'picked' FROM "projects"
  ON CONFLICT ("project_id") DO NOTHING;
INSERT INTO "project_people_members" ("project_id", "workflow_user_id")
  SELECT "project_id", "id" FROM "workflow_users" WHERE "deleted_at" IS NULL
  ON CONFLICT ("project_id", "workflow_user_id") DO NOTHING;
`

func addOrganizationPeople(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, organizationPeopleDDL, nil); err != nil {
		return fmt.Errorf("add the organization's people columns and project scopes: %w", err)
	}
	if _, err := ex.Exec(ctx, organizationPeopleBackfill, nil); err != nil {
		return fmt.Errorf("fill the organization's people columns and project scopes: %w", err)
	}
	return nil
}
