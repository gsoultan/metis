package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// archivedAuditPartsVersion adds the table the retention pass archives the
// audit log's older months into.
const archivedAuditPartsVersion = 91

// archivedAuditPartsDDL makes a new, empty table, so it rewrites no row. The
// first retention pass after it archives what is older than the months the
// audit log keeps live.
const archivedAuditPartsDDL = `
SET LOCAL lock_timeout = '2s';
CREATE TABLE IF NOT EXISTS "archived_audit_parts" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "created_at" timestamptz DEFAULT now() NOT NULL,
    "updated_at" timestamptz DEFAULT now() NOT NULL,
    "organization_id" uuid NOT NULL,
    "month" timestamptz NOT NULL,
    "part" integer NOT NULL,
    "entries" integer NOT NULL,
    "batch_operations" integer NOT NULL,
    "deviation_requests" integer NOT NULL,
    "first_at" timestamptz NOT NULL,
    "last_at" timestamptz NOT NULL,
    "record_store" varchar(32) NOT NULL,
    "record" text NOT NULL,
    PRIMARY KEY ("id")
);
CREATE UNIQUE INDEX IF NOT EXISTS "ux_archived_audit_parts_month" ON "archived_audit_parts" ("organization_id", "month", "part");
CREATE INDEX IF NOT EXISTS "ix_archived_audit_parts_created_at" ON "archived_audit_parts" ("created_at");
`

// addArchivedAuditParts adds the table to a database that does not have it.
func addArchivedAuditParts(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, archivedAuditPartsDDL, nil); err != nil {
		return fmt.Errorf("add archived_audit_parts: %w", err)
	}
	return nil
}
