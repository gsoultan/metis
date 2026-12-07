package impl

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

// beatsRepo counts the heartbeats it is given and the passes asking it to
// forget the run a process replaced, and at which beat each pass came.
type beatsRepo struct {
	repocontracts.MachineRepository
	mu       sync.Mutex
	beats    int
	replaced []int
}

func (r *beatsRepo) Heartbeat(context.Context, entities.Machine) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.beats++
	return nil
}

func (r *beatsRepo) ForgetReplaced(context.Context, entities.Machine) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.replaced = append(r.replaced, r.beats)
	return 1, nil
}

func (r *beatsRepo) ForgetQuiet(context.Context, time.Time) (int64, error)      { return 0, nil }
func (r *beatsRepo) ForgetEndedJoins(context.Context, time.Time) (int64, error) { return 0, nil }

// The run a restart replaced is removed once, and not on the first beat: a
// process with the same name and address still running has not had the time
// to say so since this one started.
func TestTheRunBeforeIsForgottenOnceFromTheSecondBeat(t *testing.T) {
	repo := &beatsRepo{}
	svc := &machineService{repo: repo, now: time.Now, every: 5 * time.Millisecond}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	svc.StartMachineHeartbeat(ctx, entities.Machine{ID: uuid.New(), Name: "imp-metis", Address: "127.0.0.1:8273"}, nil)

	deadline := time.Now().Add(5 * time.Second)
	for {
		repo.mu.Lock()
		beats, replaced := repo.beats, append([]int(nil), repo.replaced...)
		repo.mu.Unlock()
		if beats >= 5 {
			if len(replaced) != 1 || replaced[0] != 2 {
				t.Fatalf("want one pass, on the second beat; got passes at beats %v", replaced)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d beats in 5s", beats)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
