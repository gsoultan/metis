package contracts

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// AuditArchiveRepository keeps the audit log's older months, sealed, one part
// per pass for each organization and month. Each runtime keeps its own.
type AuditArchiveRepository interface {
	// Archive moves what is older than scope.Before into sealed parts and
	// returns how many rows it moved. It spans every tenant, so only the
	// system context may run it.
	Archive(ctx context.Context, scope entities.AuditArchiveScope) (int64, error)
	// Parts lists an organization's parts, newest month first. The
	// organization must be the caller's.
	Parts(ctx context.Context, organization uuid.UUID) ([]entities.AuditArchivePart, error)
	// Open reads one of an organization's parts and everything it keeps.
	Open(ctx context.Context, organization, id uuid.UUID) (entities.AuditArchivePart, entities.AuditArchiveRecord, error)
	// ArchivedThrough is the start of the month after the newest month an
	// organization has archived parts of, and false when it has none.
	ArchivedThrough(ctx context.Context, organization uuid.UUID) (time.Time, bool, error)
	// ForgetArchivedBefore deletes the parts archived before cutoff, of the
	// organizations scope names, from wherever they are kept. System
	// context only.
	ForgetArchivedBefore(ctx context.Context, cutoff time.Time, scope entities.RetentionScope) (int64, error)
}
