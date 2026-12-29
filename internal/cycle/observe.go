package cycle

import (
	"context"
	"errors"
	"strings"

	"github.com/Florian418/capsulor/internal/decision"
)

// observe lit l'état réel. L'observation reste utilisable malgré une erreur : elle dit elle-même si
// Forgejo ou Proxmox n'a pas répondu, et ne garde rien d'une réponse partielle.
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

// occupant retrouve la tentative confiée à une capsule, d'après le nom de son runner. S'il y en a
// plusieurs, le dernier créé compte : les autres sont des restes.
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

// ownerName donne la capsule pour laquelle un runner a été créé, vide s'il n'est pas à nous. Le nom le
// plus long l'emporte : le runner de « capsule-1-bis » semble aussi appartenir à « capsule-1 ».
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
