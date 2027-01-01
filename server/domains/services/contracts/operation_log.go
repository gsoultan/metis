package contracts

import (
	"context"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// OperationLogService reads the audit log: who suspended, waived, migrated,
// reassigned, held or approved what, across the caller's organization.
//
// It reads the trail the acts already write and changes nothing. Reading it
// is an administrator's of the organization: the log names every person's
// acts on every instance, which no one project's view shows.
type OperationLogService interface {
	// ListOperations returns a page of the log, newest first.
	ListOperations(ctx context.Context, query entities.OperationQuery) (entities.OperationPage, error)
	// AuditArchive lists the organization's archived parts of the log,
	// newest month first.
	AuditArchive(ctx context.Context) ([]entities.AuditArchivePart, error)
	// OpenAuditArchive reads one archived part and everything it keeps.
	OpenAuditArchive(ctx context.Context, id uuid.UUID) (entities.AuditArchivePart, entities.AuditArchiveRecord, error)
}
