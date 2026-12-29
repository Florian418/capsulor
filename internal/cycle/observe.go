package cycle

import (
	"context"
	"errors"
	"strings"

	"github.com/Florian418/capsulor/internal/decision"
)

// observe reads the real state. The observation stays usable despite an error: it tells by itself whether
// Forgejo or Proxmox did not answer, and keeps nothing from a partial answer.
func (c *Cycle) observe(ctx context.Context) (decision.Observation, error) {
	var observation decision.Observation

	attempts, runners, forgeErr := c.readForge(ctx)
	if forgeErr == nil {
		observation.ForgejoOK = true
		observation.Attempts = attempts
		observation.Runners = runners
	}

	capsules, hypervisorErr := c.readCapsules(ctx, observation.Runners)
	if hypervisorErr == nil {
		observation.ProxmoxOK = true
		observation.Capsules = capsules
	}
	return observation, errors.Join(forgeErr, hypervisorErr)
}

func (c *Cycle) readForge(ctx context.Context) ([]decision.Attempt, []decision.Runner, error) {
	attempts, err := c.forge.Attempts(ctx)
	if err != nil {
		return nil, nil, err
	}
	runners, err := c.forge.Runners(ctx)
	if err != nil {
		return nil, nil, err
	}
	return attempts, runners, nil
}

func (c *Cycle) readCapsules(ctx context.Context, runners []decision.Runner) ([]decision.Capsule, error) {
	var capsules []decision.Capsule
	for _, capsule := range c.capsules {
		state, err := c.hypervisor.State(ctx, capsule.VMID)
		if err != nil {
			return nil, err
		}
		observed := decision.Capsule{Name: capsule.Name, PoweredOn: state.PoweredOn, Uptime: state.Uptime}
		if state.PoweredOn {
			observed.Handle = c.occupant(capsule, runners)
		}
		capsules = append(capsules, observed)
	}
	return capsules, nil
}

// occupant finds the attempt handed to a capsule from its runner's name. If there are several, the last
// one created counts: the others are leftovers.
func (c *Cycle) occupant(capsule Capsule, runners []decision.Runner) string {
	var handle string
	var newest int64
	for _, runner := range runners {
		isCandidate := runner.Ephemeral && runner.InOrganization && c.ownerName(runner) == capsule.Name
		if isCandidate && runner.ID > newest {
			newest = runner.ID
			handle = strings.TrimPrefix(runner.Name, decision.RunnerPrefix(capsule.Name))
		}
	}
	return handle
}

// ownerName returns the capsule a runner was created for, empty if it is not ours. The longest name
// wins: the runner of "capsule-1-bis" also seems to belong to "capsule-1".
func (c *Cycle) ownerName(runner decision.Runner) string {
	var owner string
	for _, capsule := range c.capsules {
		matches := strings.HasPrefix(runner.Name, decision.RunnerPrefix(capsule.Name))
		if matches && len(capsule.Name) > len(owner) {
			owner = capsule.Name
		}
	}
	return owner
}
