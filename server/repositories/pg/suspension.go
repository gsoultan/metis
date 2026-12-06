package pg

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/organization"
	"github.com/gsoultan/metis/server/repositories/store/project"
)

// suspendedFor is how long a read of the suspended organizations is used
// before it is read again. Every claim of due work asks, several times a
// second on a busy server; a suspension reaches another replica within this.
// The replica that suspends or reactivates forgets its read at once.
const suspendedFor = 2 * time.Second

// suspended is the organizations the platform team suspended, and their
// projects: what a claim of due work must leave where it is.
type suspended struct {
	organizations [][16]byte
	projects      [][16]byte
}

func (s suspended) none() bool { return len(s.organizations) == 0 }

type suspensionRead struct {
	mu   sync.Mutex
	at   time.Time
	read suspended
}

// suspensions is one read per connection: organizations and projects live in
// the main database, which every connection shares, but tests open several.
var suspensions sync.Map // *db.Conn -> *suspensionRead

// suspendedScope is the suspended organizations and their projects, read from
// the main database at most every suspendedFor.
func suspendedScope(ctx context.Context, c *db.Conn) (suspended, error) {
	v, _ := suspensions.LoadOrStore(c, &suspensionRead{})
	cached, ok := v.(*suspensionRead)
	if !ok {
		return suspended{}, fmt.Errorf("the suspended organizations' read is a %T", v)
	}
	cached.mu.Lock()
	defer cached.mu.Unlock()
	if !cached.at.IsZero() && time.Since(cached.at) < suspendedFor {
		return cached.read, nil
	}
	ex, err := c.MainExecutor(ctx)
	if err != nil {
		return suspended{}, err
	}
	orgs, err := organization.New().Where(organization.SuspendedAt.IsNotNull()).Unordered().
		Limit(maxSuspended).All(ctx, ex, nil)
	if err != nil {
		return suspended{}, fmt.Errorf("could not read the suspended organizations: %w", err)
	}
	var read suspended
	for _, o := range orgs {
		read.organizations = append(read.organizations, o.ID)
	}
	if len(read.organizations) > 0 {
		projects, err := project.New().Where(project.OrganizationID.In(read.organizations...)).Unordered().
			Limit(maxSuspendedProjects).All(ctx, ex, nil)
		if err != nil {
			return suspended{}, fmt.Errorf("could not read the suspended organizations' projects: %w", err)
		}
		for _, p := range projects {
			read.projects = append(read.projects, p.ID)
		}
	}
	cached.read, cached.at = read, time.Now()
	return read, nil
}

// forgetSuspensions makes the next claim read the suspended organizations
// again, after this replica suspended or reactivated one.
func forgetSuspensions(c *db.Conn) {
	suspensions.Delete(c)
}

// The most suspended organizations and projects a claim leaves where they
// are. Far above any installation's, and a bound on what a claim carries.
const (
	maxSuspended         = 10_000
	maxSuspendedProjects = 100_000
)
