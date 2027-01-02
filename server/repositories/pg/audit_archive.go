package pg

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/internal/pkg/clamp"
	"github.com/gsoultan/metis/internal/pkg/crypto"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/archivestore"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/archivedauditpart"
	"github.com/gsoultan/metis/server/repositories/store/auditentry"
	"github.com/gsoultan/metis/server/repositories/store/batchoperation"
	"github.com/gsoultan/metis/server/repositories/store/batchoperationitem"
	"github.com/gsoultan/metis/server/repositories/store/deviationrequest"
	"github.com/gsoultan/metis/server/repositories/store/processinstance"
	"github.com/gsoultan/storm/v2/runtime"
)

// auditPartBudget is how many rows one pass of the audit archive gathers
// before it writes them: entries, operations and their results, and
// requests. A batch operation with more results than this still goes whole,
// in a part of its own.
const auditPartBudget = 5000

// auditArchivePage is how many candidates one read of the archive takes.
const auditArchivePage = 1000

// decidedRequestStatuses are the requests for a second administrator that
// nobody can act on any more. An approved request may still be applied, and
// an interrupted one resumed, so those stay.
var decidedRequestStatuses = []string{
	string(entities.DeviationRequestApplied), string(entities.DeviationRequestStale),
	string(entities.DeviationRequestRejected), string(entities.DeviationRequestExpired),
}

// errAuditArchiveRaced is a part another replica archived some of first.
var errAuditArchiveRaced = errors.New("another replica archived part of this audit month first")

type auditArchiveRepository struct{ conn }

// NewAuditArchiveRepository returns the archive of the audit log's older
// months. Each runtime archives its own audit log, into its own database.
func NewAuditArchiveRepository(c *db.Conn) contracts.AuditArchiveRepository {
	return &auditArchiveRepository{conn{conn: c}}
}

// auditMonth is one organization's calendar month.
type auditMonth struct {
	organization uuid.UUID
	month        time.Time
}

// auditGathered is what one pass gathered, by month.
type auditGathered struct {
	months map[auditMonth]*entities.AuditArchiveRecord
	rows   int
}

func (g *auditGathered) of(organization uuid.UUID, at time.Time) *entities.AuditArchiveRecord {
	key := auditMonth{organization: organization, month: entities.MonthStart(at)}
	record, ok := g.months[key]
	if !ok {
		record = &entities.AuditArchiveRecord{Version: entities.AuditArchiveRecordVersion,
			Organization: organization, Month: key.month}
		g.months[key] = record
	}
	return record
}

func (g *auditGathered) full() bool { return g.rows >= auditPartBudget }

// Archive moves the audit log's rows from before scope.Before into sealed
// parts, one per organization and month, and returns how many rows it moved.
//
// It takes the entries that name who acted, the batch operations that are no
// longer running, and the requests for a second administrator nobody can act
// on any more. It never takes a row about an instance that is still in the
// working tables, whatever its state: that instance's trail and its requests
// stay whole while it is there, and leave with it when it is archived. A row
// whose project scope does not name stays where it is.
//
// A part is written to the archive store before the transaction that records
// it and removes its rows: no call to a bucket or a file system is made while
// the rows are locked. A part whose rows another replica took first is rolled
// back and its object removed.
func (r *auditArchiveRepository) Archive(ctx context.Context, scope entities.AuditArchiveScope) (int64, error) {
	if !entities.IsSystemContext(ctx) {
		return 0, fmt.Errorf("%w: archiving the audit log spans every tenant", apierr.ErrForbidden)
	}
	if scope.Before.IsZero() || len(scope.Organizations) == 0 {
		return 0, nil
	}
	var moved int64
	for {
		if err := ctx.Err(); err != nil {
			return moved, err
		}
		gathered, err := r.gather(ctx, scope)
		if err != nil {
			return moved, err
		}
		if len(gathered.months) == 0 {
			return moved, nil
		}
		n, err := r.writeParts(ctx, gathered)
		moved += n
		if err != nil {
			return moved, err
		}
		if !gathered.full() || n == 0 {
			return moved, nil
		}
	}
}

// gather reads up to a part's budget of rows to archive, oldest first.
func (r *auditArchiveRepository) gather(ctx context.Context, scope entities.AuditArchiveScope) (*auditGathered, error) {
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	gathered := &auditGathered{months: map[auditMonth]*entities.AuditArchiveRecord{}}
	if err := gatherAuditEntries(ctx, ex, scope, gathered); err != nil {
		return nil, err
	}
	if err := gatherBatchOperations(ctx, ex, scope, gathered); err != nil {
		return nil, err
	}
	if err := gatherDeviationRequests(ctx, ex, scope, gathered); err != nil {
		return nil, err
	}
	return gathered, nil
}

func gatherAuditEntries(ctx context.Context, ex runtime.Executor, scope entities.AuditArchiveScope, gathered *auditGathered) error {
	q := auditentry.New().
		Where(auditentry.Actor.IsNotNull(), auditentry.CreatedAt.Lt(scope.Before)).
		Order(auditentry.CreatedAt.Asc(), auditentry.Seq.Asc(), auditentry.ID.Asc()).
		Limit(auditArchivePage)
	for !gathered.full() {
		rows, err := q.All(ctx, ex, nil)
		if err != nil {
			return fmt.Errorf("could not read the audit log to archive: %w", err)
		}
		instances := make([][16]byte, 0, len(rows))
		for _, row := range rows {
			if row.InstanceID != uuid.Nil {
				instances = append(instances, row.InstanceID)
			}
		}
		live, err := instancesInWorkingTables(ctx, ex, instances)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if gathered.full() {
				return nil
			}
			if _, ok := live[row.InstanceID]; ok {
				continue
			}
			organization, ok := scope.Organizations[row.ProjectID]
			if !ok {
				continue
			}
			entry, err := archivedEntryFrom(row)
			if err != nil {
				return err
			}
			record := gathered.of(organization, row.CreatedAt)
			record.Entries = append(record.Entries, entry)
			gathered.rows++
		}
		if len(rows) < auditArchivePage {
			return nil
		}
		q = q.After(rows[len(rows)-1])
	}
	return nil
}

func gatherBatchOperations(ctx context.Context, ex runtime.Executor, scope entities.AuditArchiveScope, gathered *auditGathered) error {
	q := batchoperation.New().
		Where(batchoperation.Status.NotEq(string(entities.BatchRunning)),
			batchoperation.CreatedAt.Lt(scope.Before), batchoperation.UpdatedAt.Lt(scope.Before)).
		Order(batchoperation.CreatedAt.Asc(), batchoperation.ID.Asc()).
		Limit(auditArchivePage)
	for !gathered.full() {
		rows, err := q.All(ctx, ex, nil)
		if err != nil {
			return fmt.Errorf("could not read the batch operations to archive: %w", err)
		}
		for _, row := range rows {
			if gathered.full() {
				return nil
			}
			if _, ok := scope.Organizations[row.ProjectID]; !ok {
				continue
			}
			items, err := batchItemsOf(ctx, ex, row.ID)
			if err != nil {
				return err
			}
			record := gathered.of(row.OrganizationID, row.CreatedAt)
			record.BatchOperations = append(record.BatchOperations,
				entities.ArchivedBatchOperation{Operation: batchOperationFrom(row), Items: items})
			gathered.rows += 1 + len(items)
		}
		if len(rows) < auditArchivePage {
			return nil
		}
		q = q.After(rows[len(rows)-1])
	}
	return nil
}

func batchItemsOf(ctx context.Context, ex runtime.Executor, operation [16]byte) ([]entities.BatchItem, error) {
	q := batchoperationitem.New().Where(batchoperationitem.BatchOperationID.Eq(operation)).
		Order(batchoperationitem.ID.Asc()).Limit(auditArchivePage)
	items := []entities.BatchItem{}
	for {
		rows, err := q.All(ctx, ex, nil)
		if err != nil {
			return nil, fmt.Errorf("could not read the results of batch operation %x: %w", operation, err)
		}
		for _, row := range rows {
			items = append(items, batchItemFrom(row))
		}
		if len(rows) < auditArchivePage {
			return items, nil
		}
		q = q.After(rows[len(rows)-1])
	}
}

func gatherDeviationRequests(ctx context.Context, ex runtime.Executor, scope entities.AuditArchiveScope, gathered *auditGathered) error {
	q := deviationrequest.New().
		Where(deviationrequest.Status.In(decidedRequestStatuses...),
			deviationrequest.CreatedAt.Lt(scope.Before), deviationrequest.UpdatedAt.Lt(scope.Before)).
		Order(deviationrequest.CreatedAt.Asc(), deviationrequest.ID.Asc()).
		Limit(auditArchivePage)
	for !gathered.full() {
		rows, err := q.All(ctx, ex, nil)
		if err != nil {
			return fmt.Errorf("could not read the requests to archive: %w", err)
		}
		instances := make([][16]byte, 0, len(rows))
		for _, row := range rows {
			if row.InstanceID.Valid {
				instances = append(instances, row.InstanceID.V)
			}
		}
		live, err := instancesInWorkingTables(ctx, ex, instances)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if gathered.full() {
				return nil
			}
			if _, ok := live[row.InstanceID.V]; ok && row.InstanceID.Valid {
				continue
			}
			organization, ok := scope.Organizations[row.ProjectID]
			if !ok {
				continue
			}
			request, err := readableRequestFrom(row)
			if err != nil {
				return err
			}
			record := gathered.of(organization, row.CreatedAt)
			record.DeviationRequests = append(record.DeviationRequests, request)
			gathered.rows++
		}
		if len(rows) < auditArchivePage {
			return nil
		}
		q = q.After(rows[len(rows)-1])
	}
	return nil
}

// instancesInWorkingTables is which of ids still have a row in
// process_instances, in any state.
func instancesInWorkingTables(ctx context.Context, ex runtime.Executor, ids [][16]byte) (map[[16]byte]struct{}, error) {
	live := map[[16]byte]struct{}{}
	if len(ids) == 0 {
		return live, nil
	}
	rows, err := processinstance.New().WithDeleted().Where(processinstance.ID.In(ids...)).
		Limit(int64(len(ids))).All(ctx, ex, nil)
	if err != nil {
		return nil, fmt.Errorf("could not read which instances are still in the working tables: %w", err)
	}
	for _, row := range rows {
		live[row.ID] = struct{}{}
	}
	return live, nil
}

func archivedEntryFrom(row auditentry.Row) (entities.ArchivedAuditEntry, error) {
	model, err := auditFrom(row)
	if err != nil {
		return entities.ArchivedAuditEntry{}, err
	}
	return entities.ArchivedAuditEntry{
		ID: row.ID, CreatedAt: row.CreatedAt, Seq: row.Seq,
		ProjectID: row.ProjectID, InstanceID: row.InstanceID,
		Type: row.Type, NodeID: model.NodeID, NodeName: model.NodeName,
		Message: row.Message, Narrative: model.Narrative, Data: model.Data, Actor: model.Actor,
	}, nil
}

// writeParts writes one part for each organization's month gathered, oldest
// month first, and returns how many rows they moved.
func (r *auditArchiveRepository) writeParts(ctx context.Context, gathered *auditGathered) (int64, error) {
	months := make([]auditMonth, 0, len(gathered.months))
	for key := range gathered.months {
		months = append(months, key)
	}
	slices.SortFunc(months, func(a, b auditMonth) int {
		if c := a.month.Compare(b.month); c != 0 {
			return c
		}
		return bytes.Compare(a.organization[:], b.organization[:])
	})
	var moved int64
	for _, key := range months {
		n, err := r.writePart(ctx, gathered.months[key])
		if errors.Is(err, errAuditArchiveRaced) {
			continue
		}
		if err != nil {
			return moved, err
		}
		moved += n
	}
	return moved, nil
}

func (r *auditArchiveRepository) writePart(ctx context.Context, record *entities.AuditArchiveRecord) (int64, error) {
	kind, sealed, stored, err := sealAuditRecord(ctx, record)
	if err != nil {
		return 0, err
	}
	first, last := recordSpan(record)
	var moved int64
	err = r.conn.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		part, err := nextAuditPart(txCtx, ex, record.Organization, record.Month)
		if err != nil {
			return err
		}
		ins := archivedauditpart.Create()
		ins.SetOrganizationID(record.Organization)
		ins.SetMonth(record.Month)
		ins.SetPart(part)
		ins.SetEntries(clamp.Int32(len(record.Entries)))
		ins.SetBatchOperations(clamp.Int32(len(record.BatchOperations)))
		ins.SetDeviationRequests(clamp.Int32(len(record.DeviationRequests)))
		ins.SetFirstAt(first)
		ins.SetLastAt(last)
		ins.SetRecordStore(kind)
		ins.SetRecord(sealed)
		if _, err := ins.Insert(txCtx, ex); err != nil {
			return fmt.Errorf("could not record the archived audit part: %w", err)
		}
		moved, err = removeArchivedAuditRows(txCtx, ex, record)
		return err
	})
	if err != nil {
		if stored != nil {
			if forgetErr := stored.forget(ctx); forgetErr != nil {
				err = errors.Join(err, forgetErr)
			}
		}
		return 0, err
	}
	return moved, nil
}

// nextAuditPart is the number the next part of a month takes. Two replicas
// that take the same number race on the unique index, and one rolls back.
func nextAuditPart(ctx context.Context, ex runtime.Executor, organization uuid.UUID, month time.Time) (int32, error) {
	last, ok, err := archivedauditpart.New().
		Where(archivedauditpart.OrganizationID.Eq(organization), archivedauditpart.Month.Eq(month)).
		Order(archivedauditpart.Part.Desc()).
		OneSummary(ctx, ex)
	if err != nil {
		return 0, fmt.Errorf("could not read the month's archived parts: %w", err)
	}
	if !ok {
		return 1, nil
	}
	return last.Part + 1, nil
}

// removeArchivedAuditRows removes what a part holds, and refuses the part if
// any of it is already gone: another replica archived it first.
func removeArchivedAuditRows(ctx context.Context, ex runtime.Executor, record *entities.AuditArchiveRecord) (int64, error) {
	var moved int64
	if ids := make([][16]byte, 0, len(record.Entries)); len(record.Entries) > 0 {
		for _, entry := range record.Entries {
			ids = append(ids, entry.ID)
		}
		n, err := auditentry.New().Where(auditentry.ID.In(ids...)).HardDeleteAll(ctx, ex)
		if err != nil {
			return 0, fmt.Errorf("could not remove the archived audit entries: %w", err)
		}
		if n != int64(len(ids)) {
			return 0, errAuditArchiveRaced
		}
		moved += n
	}
	for _, archived := range record.BatchOperations {
		operation := [16]byte(archived.Operation.ID)
		n, err := batchoperationitem.New().Where(batchoperationitem.BatchOperationID.Eq(operation)).DeleteAll(ctx, ex)
		if err != nil {
			return 0, fmt.Errorf("could not remove the archived results of a batch operation: %w", err)
		}
		if n != int64(len(archived.Items)) {
			return 0, errAuditArchiveRaced
		}
		n2, err := batchoperation.New().Where(batchoperation.ID.Eq(operation),
			batchoperation.Status.NotEq(string(entities.BatchRunning))).DeleteAll(ctx, ex)
		if err != nil {
			return 0, fmt.Errorf("could not remove the archived batch operation: %w", err)
		}
		if n2 != 1 {
			return 0, errAuditArchiveRaced
		}
		moved += n + n2
	}
	if len(record.DeviationRequests) > 0 {
		ids := make([][16]byte, 0, len(record.DeviationRequests))
		for _, request := range record.DeviationRequests {
			ids = append(ids, request.ID)
		}
		n, err := deviationrequest.New().
			Where(deviationrequest.ID.In(ids...), deviationrequest.Status.In(decidedRequestStatuses...)).
			DeleteAll(ctx, ex)
		if err != nil {
			return 0, fmt.Errorf("could not remove the archived requests: %w", err)
		}
		if n != int64(len(ids)) {
			return 0, errAuditArchiveRaced
		}
		moved += n
	}
	return moved, nil
}

// recordSpan is when the earliest and latest of a record's rows were made.
func recordSpan(record *entities.AuditArchiveRecord) (time.Time, time.Time) {
	var at []time.Time
	for _, entry := range record.Entries {
		at = append(at, entry.CreatedAt)
	}
	for _, archived := range record.BatchOperations {
		at = append(at, archived.Operation.CreatedAt)
	}
	for _, request := range record.DeviationRequests {
		at = append(at, request.CreatedAt)
	}
	if len(at) == 0 {
		return record.Month, record.Month
	}
	return slices.MinFunc(at, time.Time.Compare), slices.MaxFunc(at, time.Time.Compare)
}

// storedAuditRecord is a part's record written outside the database.
type storedAuditRecord struct {
	store archivestore.Store
	name  string
}

func (s *storedAuditRecord) forget(ctx context.Context) error {
	return s.store.Delete(ctx, s.name)
}

// sealAuditRecord encodes, compresses and seals a part's record. With a store
// chosen for the archive, the record is written to it, sealed with a key of
// its own, and what the row keeps is the sealed name and key.
func sealAuditRecord(ctx context.Context, record *entities.AuditArchiveRecord) (string, string, *storedAuditRecord, error) {
	plain, err := json.Marshal(record)
	if err != nil {
		return "", "", nil, fmt.Errorf("encode the audit part: %w", err)
	}
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write(plain); err != nil {
		return "", "", nil, fmt.Errorf("compress the audit part: %w", err)
	}
	if err := zw.Close(); err != nil {
		return "", "", nil, fmt.Errorf("compress the audit part: %w", err)
	}
	store := archivestore.Writer()
	if store == nil {
		sealed, err := sealedText(compressed.String())
		return recordInDatabase, sealed, nil, err
	}
	key := make([]byte, recordKeyBytes)
	if _, err := rand.Read(key); err != nil {
		return "", "", nil, err
	}
	sealedBlob, err := crypto.EncryptWithKey(compressed.String(), key)
	if err != nil {
		return "", "", nil, fmt.Errorf("seal the audit part: %w", err)
	}
	located := externalRecord{Name: auditRecordName(record), Key: key}
	if err := store.Put(ctx, located.Name, []byte(sealedBlob)); err != nil {
		return "", "", nil, err
	}
	stored := &storedAuditRecord{store: store, name: located.Name}
	locator, err := sealLocator(located)
	if err != nil {
		return "", "", nil, errors.Join(err, stored.forget(ctx))
	}
	return store.Kind(), locator, stored, nil
}

// auditRecordName is a part's name in its store: under audit/ and its
// organization, so an organization's parts can be found together, and
// unique to the attempt.
func auditRecordName(record *entities.AuditArchiveRecord) string {
	return "audit/" + record.Organization.String() + "/" + record.Month.Format("2006-01") + "-" + uuid.NewString()
}

// Parts lists an organization's archived parts, newest month first.
func (r *auditArchiveRepository) Parts(ctx context.Context, organization uuid.UUID) ([]entities.AuditArchivePart, error) {
	if err := r.requireOwnOrganization(ctx, organization); err != nil {
		return nil, err
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := archivedauditpart.New().
		Where(archivedauditpart.OrganizationID.Eq(organization)).
		Order(archivedauditpart.Month.Desc(), archivedauditpart.Part.Asc()).
		Limit(int64(maxAuditArchiveParts)).
		AllSummary(ctx, ex)
	if err != nil {
		return nil, fmt.Errorf("could not read the archived audit log: %w", err)
	}
	parts := make([]entities.AuditArchivePart, 0, len(rows))
	for _, row := range rows {
		parts = append(parts, auditPartFrom(row))
	}
	return parts, nil
}

// ArchivedThrough is the start of the month after the newest month the
// organization has archived parts of.
func (r *auditArchiveRepository) ArchivedThrough(ctx context.Context, organization uuid.UUID) (time.Time, bool, error) {
	if err := r.requireOwnOrganization(ctx, organization); err != nil {
		return time.Time{}, false, err
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return time.Time{}, false, err
	}
	newest, ok, err := archivedauditpart.New().
		Where(archivedauditpart.OrganizationID.Eq(organization)).
		Order(archivedauditpart.Month.Desc()).
		OneSummary(ctx, ex)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return newest.Month.UTC().AddDate(0, 1, 0), true, nil
}

// maxAuditArchiveParts is the most parts the list reads: a century of
// months, each in several parts.
const maxAuditArchiveParts = 10000

// Open reads one of an organization's parts and its record.
func (r *auditArchiveRepository) Open(ctx context.Context, organization, id uuid.UUID) (entities.AuditArchivePart, entities.AuditArchiveRecord, error) {
	if err := r.requireOwnOrganization(ctx, organization); err != nil {
		return entities.AuditArchivePart{}, entities.AuditArchiveRecord{}, err
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return entities.AuditArchivePart{}, entities.AuditArchiveRecord{}, err
	}
	row, ok, err := archivedauditpart.New().
		Where(archivedauditpart.ID.Eq(id), archivedauditpart.OrganizationID.Eq(organization)).
		One(ctx, ex)
	if err != nil {
		return entities.AuditArchivePart{}, entities.AuditArchiveRecord{}, fmt.Errorf("could not read the archived audit part: %w", err)
	}
	if !ok {
		return entities.AuditArchivePart{}, entities.AuditArchiveRecord{}, fmt.Errorf("%w: no archived audit part %s", apierr.ErrNotFound, id)
	}
	record, err := openAuditRecord(ctx, row.RecordStore, row.Record)
	if err != nil {
		return entities.AuditArchivePart{}, entities.AuditArchiveRecord{}, fmt.Errorf("could not open archived audit part %s: %w", id, err)
	}
	part := auditPartFrom(archivedauditpart.SummaryRow{ID: row.ID, CreatedAt: row.CreatedAt,
		OrganizationID: row.OrganizationID, Month: row.Month, Part: row.Part, Entries: row.Entries,
		BatchOperations: row.BatchOperations, DeviationRequests: row.DeviationRequests,
		FirstAt: row.FirstAt, LastAt: row.LastAt})
	return part, record, nil
}

func openAuditRecord(ctx context.Context, kind, sealed string) (entities.AuditArchiveRecord, error) {
	var compressed string
	if kind == recordInDatabase {
		opened, err := openedText(sealed)
		if err != nil {
			return entities.AuditArchiveRecord{}, err
		}
		compressed = opened
	} else {
		store, ok := archivestore.Reader(kind)
		if !ok {
			return entities.AuditArchiveRecord{}, fmt.Errorf("the record is kept in the %s store, which this server is not configured to read", kind)
		}
		located, err := openLocator(sealed)
		if err != nil {
			return entities.AuditArchiveRecord{}, err
		}
		blob, err := store.Get(ctx, located.Name)
		if err != nil {
			return entities.AuditArchiveRecord{}, err
		}
		if compressed, err = crypto.DecryptWithKey(string(blob), located.Key); err != nil {
			return entities.AuditArchiveRecord{}, fmt.Errorf("open: %w", err)
		}
	}
	zr, err := gzip.NewReader(bytes.NewReader([]byte(compressed)))
	if err != nil {
		return entities.AuditArchiveRecord{}, fmt.Errorf("decompress: %w", err)
	}
	plain, err := io.ReadAll(io.LimitReader(zr, maxArchiveRecordBytes+1))
	if err != nil {
		return entities.AuditArchiveRecord{}, fmt.Errorf("decompress: %w", err)
	}
	if len(plain) > maxArchiveRecordBytes {
		return entities.AuditArchiveRecord{}, fmt.Errorf("the record inflates past %d MiB", maxArchiveRecordBytes>>20)
	}
	var record entities.AuditArchiveRecord
	if err := json.Unmarshal(plain, &record); err != nil {
		return entities.AuditArchiveRecord{}, fmt.Errorf("decode: %w", err)
	}
	if record.Version != entities.AuditArchiveRecordVersion {
		return entities.AuditArchiveRecord{}, fmt.Errorf("the record is of shape %d, and this release reads shape %d",
			record.Version, entities.AuditArchiveRecordVersion)
	}
	return record, nil
}

func auditPartFrom(row archivedauditpart.SummaryRow) entities.AuditArchivePart {
	return entities.AuditArchivePart{
		ID: row.ID, Organization: row.OrganizationID, Month: row.Month.UTC(), Part: int(row.Part),
		ArchivedAt: row.CreatedAt, Entries: int(row.Entries), BatchOperations: int(row.BatchOperations),
		DeviationRequests: int(row.DeviationRequests), FirstAt: row.FirstAt, LastAt: row.LastAt,
	}
}

// ForgetArchivedBefore deletes the parts archived before cutoff, of the
// organizations scope names, a batch at a time, oldest first, and then the
// copies of them kept outside the database.
func (r *auditArchiveRepository) ForgetArchivedBefore(ctx context.Context, cutoff time.Time, scope entities.RetentionScope) (int64, error) {
	if !entities.IsSystemContext(ctx) {
		return 0, fmt.Errorf("%w: forgetting the archived audit log spans every tenant", apierr.ErrForbidden)
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return 0, err
	}
	old := archivedauditpart.New().Where(archivedauditpart.CreatedAt.Lt(cutoff.UTC()))
	switch {
	case len(scope.Only) > 0:
		old = old.Where(archivedauditpart.OrganizationID.In(uuidsToRaw(scope.Only)...))
	case len(scope.Except) > 0:
		old = old.Where(archivedauditpart.OrganizationID.NotIn(uuidsToRaw(scope.Except)...))
	}
	old = old.Order(archivedauditpart.CreatedAt.Asc(), archivedauditpart.ID.Asc()).Limit(forgetArchiveBatch)
	var removed int64
	for {
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		rows, err := old.All(ctx, ex, nil)
		if err != nil {
			return removed, fmt.Errorf("could not read old archived audit parts: %w", err)
		}
		if len(rows) == 0 {
			return removed, nil
		}
		ids := make([][16]byte, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		n, err := archivedauditpart.New().Where(archivedauditpart.ID.In(ids...)).DeleteAll(ctx, ex)
		removed += n
		if err != nil {
			return removed, fmt.Errorf("could not forget old archived audit parts: %w", err)
		}
		var errs []error
		for _, row := range rows {
			if row.RecordStore == recordInDatabase {
				continue
			}
			store, ok := archivestore.Reader(row.RecordStore)
			if !ok {
				errs = append(errs, fmt.Errorf("audit part %x's record is in the %s store, which this server is not configured to reach", row.ID, row.RecordStore))
				continue
			}
			located, err := openLocator(row.Record)
			if err != nil {
				errs = append(errs, fmt.Errorf("audit part %x's record: %w", row.ID, err))
				continue
			}
			if err := store.Delete(ctx, located.Name); err != nil {
				errs = append(errs, err)
			}
		}
		if err := errors.Join(errs...); err != nil {
			return removed, fmt.Errorf("removed old archived audit parts, and could not remove some of their records from their store: %w", err)
		}
		if len(rows) < forgetArchiveBatch {
			return removed, nil
		}
	}
}
