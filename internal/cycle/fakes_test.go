package cycle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/Florian418/capsulor/internal/decision"
	"github.com/Florian418/capsulor/internal/forgejo"
	"github.com/Florian418/capsulor/internal/proxmox"
)

// journal records the actions received, and fails the ones it is told to.
type journal struct {
	calls []string
	fail  map[string]bool
}

func (j *journal) record(call string) error {
	if j == nil {
		return nil
	}
	j.calls = append(j.calls, call)
	if j.fail[call] {
		return errors.New("simulated failure:" + call)
	}
	return nil
}

type fakeForge struct {
	attempts    []decision.Attempt
	runners     []decision.Runner
	attemptsErr error
	runnersErr  error
	journal     *journal
}

func (f *fakeForge) Attempts(context.Context) ([]decision.Attempt, error) {
	return f.attempts, f.attemptsErr
}

func (f *fakeForge) Runners(context.Context) ([]decision.Runner, error) {
	return f.runners, f.runnersErr
}

func (f *fakeForge) CreateRunner(_ context.Context, name string) (forgejo.Registration, error) {
	if err := f.journal.record("create " + name); err != nil {
		return forgejo.Registration{}, err
	}
	return forgejo.Registration{ID: 7, UUID: "uuid-a", Token: "secret-a"}, nil
}

func (f *fakeForge) DeleteRunner(_ context.Context, id int64) error {
	return f.journal.record(fmt.Sprintf("delete %d", id))
}

type fakeHypervisor struct {
	states  map[int]proxmox.State // a VM missing from the list gives an error
	denied  map[int]bool          // VMs on which the token has no privileges
	journal *journal
}

func (f *fakeHypervisor) CheckPermissions(_ context.Context, vmid int) error {
	if f.denied[vmid] {
		return fmt.Errorf("privileges of VM %d", vmid)
	}
	return nil
}

func (f *fakeHypervisor) State(_ context.Context, vmid int) (proxmox.State, error) {
	state, exists := f.states[vmid]
	if !exists {
		return proxmox.State{}, errors.New("VM silent")
	}
	return state, nil
}

func (f *fakeHypervisor) Rollback(_ context.Context, vmid int, snapshot string) error {
	return f.journal.record(fmt.Sprintf("roll back %d %s", vmid, snapshot))
}

func (f *fakeHypervisor) Start(_ context.Context, vmid int) error {
	return f.journal.record(fmt.Sprintf("start %d", vmid))
}

func (f *fakeHypervisor) Stop(_ context.Context, vmid int) error {
	return f.journal.record(fmt.Sprintf("stop %d", vmid))
}

func (f *fakeHypervisor) WriteFile(_ context.Context, vmid int, path, content string) error {
	return f.journal.record(fmt.Sprintf("write %d %s %q", vmid, path, content))
}

var (
	capsule1    = Capsule{Name: "capsule-1", VMID: 134, Snapshot: "clean"}
	capsule1Bis = Capsule{Name: "capsule-1-bis", VMID: 135, Snapshot: "clean"}
)

func newTestCycle(forge Forge, hypervisor Hypervisor, capsules []Capsule) *Cycle {
	config := decision.Config{
		Labels:         []string{"docker"},
		MaxStartup:     3 * time.Minute,
		MaxWait:        10 * time.Minute,
		MaxJobDuration: 2 * time.Hour,
		MaxShutdown:    2 * time.Minute,
	}
	cycle := New(forge, hypervisor, config, capsules, slog.New(slog.NewTextHandler(io.Discard, nil)))
	cycle.now = func() time.Time { return start }
	return cycle
}
