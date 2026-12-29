package cycle

import (
	"context"
	"fmt"
	"slices"

	"github.com/Florian418/capsulor/internal/decision"
)

// Files expected by the VM. The presence of readyFile triggers the job: it is written last.
const (
	tokenFile = "/run/capsulor/token"
	jobFile   = "/run/capsulor/job.env"
	readyFile = "/run/capsulor/ready"
)

// act carries out the decision. A failed action is logged, then reconsidered on the next cycle.
func (c *Cycle) act(ctx context.Context, observation decision.Observation, choice decision.Decision) {
	for _, name := range choice.Conflicts {
		c.logger.Warn("another runner has our labels: nothing launched", "runner", name)
	}
	for _, stop := range choice.Stops {
		c.stop(ctx, stop)
	}
	for _, id := range choice.OrphanRunners {
		c.deleteRunner(ctx, id)
	}
	for _, capsule := range observation.Capsules {
		isStopping := slices.ContainsFunc(choice.Stops, func(stop decision.Stop) bool {
			return stop.Capsule == capsule.Name
		})
		if capsule.PoweredOn && !isStopping && c.memory.awaitsDeposit(capsule.Name) {
			c.deposit(ctx, c.find(capsule.Name))
		}
	}
	for _, launch := range choice.Launches {
		c.launch(ctx, c.find(launch.Capsule), launch.Handle)
	}
}

// stop powers off a capsule. Its runner, if it still exists, is deleted on the next cycle like any
// orphan runner.
func (c *Cycle) stop(ctx context.Context, stop decision.Stop) {
	logger := c.logger.With("capsule", stop.Capsule, "handle", c.memory.handle(stop.Capsule), "reason", stop.Reason)
	if err := c.hypervisor.Stop(ctx, c.find(stop.Capsule).VMID); err != nil {
		logger.Error("failed to stop the capsule", "error", err)
		return
	}
	logger.Warn("capsule stopped")
}

func (c *Cycle) deleteRunner(ctx context.Context, id int64) {
	if err := c.forge.DeleteRunner(ctx, id); err != nil {
		c.logger.Error("failed to delete an orphan runner", "runner_id", id, "error", err)
		return
	}
	c.logger.Info("orphan runner deleted", "runner_id", id)
}

// launch resets a capsule, powers it on and creates its runner. The token is deposited on a later cycle,
// once the VM's system has booted. After a failure, a capsule left powered on has no known occupant:
// it will be stopped.
func (c *Cycle) launch(ctx context.Context, capsule Capsule, handle string) {
	logger := c.logger.With("capsule", capsule.Name, "handle", handle)
	fail := func(step string, err error) {
		c.memory.capsuleFailed(capsule.Name, c.now())
		logger.Error("launch failed", "step", step, "error", err)
	}

	if err := c.hypervisor.Rollback(ctx, capsule.VMID, capsule.Snapshot); err != nil {
		fail("rollback to the clean state", err)
		return
	}
	if err := c.hypervisor.Start(ctx, capsule.VMID); err != nil {
		fail("power-on", err)
		return
	}
	registration, err := c.forge.CreateRunner(ctx, decision.RunnerPrefix(capsule.Name)+handle)
	if err != nil {
		fail("runner creation", err)
		return
	}
	c.memory.launched(capsule.Name, handle, registration)
	logger.Info("capsule launched")
}

// deposit hands the token and the job to a powered-on capsule. As long as its agent does not answer,
// it is tried again on the next cycle.
func (c *Cycle) deposit(ctx context.Context, capsule Capsule) {
	handle := c.memory.handle(capsule.Name)
	registration := c.memory.registration(capsule.Name)
	logger := c.logger.With("capsule", capsule.Name, "handle", handle)

	job := fmt.Sprintf("CAPSULOR_UUID=%s\nCAPSULOR_HANDLE=%s\n", registration.UUID, handle)
	if err := c.hypervisor.WriteFile(ctx, capsule.VMID, tokenFile, string(registration.Token)); err != nil {
		logger.Info("the capsule is not ready yet", "error", err)
		return
	}
	if err := c.hypervisor.WriteFile(ctx, capsule.VMID, jobFile, job); err != nil {
		logger.Info("the capsule is not ready yet", "error", err)
		return
	}
	// The job starts as soon as this file exists: an error does not prove that it has not started.
	if err := c.hypervisor.WriteFile(ctx, capsule.VMID, readyFile, "1"); err != nil {
		logger.Warn("the job may have already started", "error", err)
	}
	c.memory.deposited(capsule.Name, c.now())
	logger.Info("job handed to the capsule")
}

// find looks up a capsule in the configuration. The decision names no others.
func (c *Cycle) find(name string) Capsule {
	i := slices.IndexFunc(c.capsules, func(capsule Capsule) bool { return capsule.Name == name })
	return c.capsules[i]
}
