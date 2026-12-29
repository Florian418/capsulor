// Package cycle runs Capsulor: observe Forgejo and Proxmox, decide, act.
package cycle

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Florian418/capsulor/internal/decision"
	"github.com/Florian418/capsulor/internal/forgejo"
	"github.com/Florian418/capsulor/internal/proxmox"
)

// Forge is what the loop needs from Forgejo.
type Forge interface {
	Attempts(ctx context.Context) ([]decision.Attempt, error)
	Runners(ctx context.Context) ([]decision.Runner, error)
	CreateRunner(ctx context.Context, name string) (forgejo.Registration, error)
	DeleteRunner(ctx context.Context, id int64) error
}

// Hypervisor is what the loop needs from Proxmox.
type Hypervisor interface {
	CheckPermissions(ctx context.Context, vmid int) error
	State(ctx context.Context, vmid int) (proxmox.State, error)
	Rollback(ctx context.Context, vmid int, snapshot string) error
	Start(ctx context.Context, vmid int) error
	Stop(ctx context.Context, vmid int) error
	WriteFile(ctx context.Context, vmid int, path, content string) error
}

// Capsule is a disposable VM and its clean snapshot.
type Capsule struct {
	Name     string
	VMID     int
	Snapshot string
}

// Cycle links Forgejo, Proxmox and the decision. Its actions run one after another, never in parallel.
type Cycle struct {
	forge      Forge
	hypervisor Hypervisor
	config     decision.Config
	capsules   []Capsule
	logger     *slog.Logger
	memory     *memory
	now        func() time.Time

	silence     silence   // who has been silent since the last cycle
	silentSince time.Time // start of the current outage
}

// New prepares the loop for these capsules.
func New(forge Forge, hypervisor Hypervisor, config decision.Config, capsules []Capsule, logger *slog.Logger) *Cycle {
	return &Cycle{
		forge:      forge,
		hypervisor: hypervisor,
		config:     config,
		capsules:   capsules,
		logger:     logger,
		memory:     newMemory(),
		now:        time.Now,
	}
}

// Check verifies, without changing anything, that Forgejo and Proxmox answer, and that the Proxmox token
// has all its privileges. Forgejo does not allow that second check.
func (c *Cycle) Check(ctx context.Context) error {
	_, err := c.observe(ctx)
	problems := []error{err}
	for _, capsule := range c.capsules {
		problems = append(problems, c.hypervisor.CheckPermissions(ctx, capsule.VMID))
	}
	return errors.Join(problems...)
}

// Run repeats cycles until ctx is cancelled. The current cycle runs to its end, so that no launch is
// left half done; running jobs continue without Capsulor.
func (c *Cycle) Run(ctx context.Context, interval time.Duration) {
	for {
		c.RunOnce(context.WithoutCancel(ctx))
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// RunOnce runs one full cycle: observe, remember, decide, act.
func (c *Cycle) RunOnce(ctx context.Context) {
	observation, err := c.observe(ctx)
	c.logSilence(observation, err)
	for _, end := range c.memory.complete(&observation, c.now()) {
		c.logEnding(end)
	}
	c.act(ctx, observation, decision.Decide(c.config, observation))
}

// logEnding logs the end of an occupancy. Capsulor does not know whether the job succeeded: Forgejo does.
func (c *Cycle) logEnding(end ending) {
	logger := c.logger.With("capsule", end.capsule, "handle", end.handle)
	switch end.status {
	case decision.Waiting:
		logger.Warn("capsule off before the job started: it will be relaunched")
	case decision.Running:
		logger.Warn("capsule off, but Forgejo still sees the job running")
	default:
		logger.Info("job finished, capsule free")
	}
}
