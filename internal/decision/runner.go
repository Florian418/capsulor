package decision

import (
	"slices"
	"strings"
)

// Runner is a job executor registered in Forgejo.
type Runner struct {
	ID             int64
	Name           string
	Labels         []string
	Ephemeral      bool // only valid for a single job
	InOrganization bool // registered in Capsulor's organization, not for the whole instance or a single repository
}

// findConflicts returns the foreign runners that have a label reserved for Capsulor. They could take a
// job meant for a capsule.
func findConflicts(config Config, observation Observation) []string {
	var conflicts []string
	for _, runner := range observation.Runners {
		if sharesLabel(runner, config.Labels) && !isOurs(runner, observation.Capsules) {
			conflicts = append(conflicts, runner.Name)
		}
	}
	return conflicts
}

// sharesLabel tells whether the runner has at least one of these labels.
func sharesLabel(runner Runner, labels []string) bool {
	return slices.ContainsFunc(runner.Labels, func(label string) bool {
		return slices.Contains(labels, label)
	})
}

// findOrphanRunners returns the runners created by Capsulor for a capsule that is no longer working.
func findOrphanRunners(observation Observation) []int64 {
	if !observation.ForgejoOK {
		return nil
	}
	var orphans []int64
	for _, runner := range observation.Runners {
		isDeletable := runner.Ephemeral && runner.InOrganization && isOurs(runner, observation.Capsules)
		if isDeletable && !isInUse(runner, observation.Capsules) {
			orphans = append(orphans, runner.ID)
		}
	}
	return orphans
}

// isInUse tells whether an occupied capsule may be using this runner. All are checked: the runner of
// "capsule-1-bis" also seems to belong to "capsule-1".
func isInUse(runner Runner, capsules []Capsule) bool {
	return slices.ContainsFunc(capsules, func(capsule Capsule) bool {
		return capsule.isOccupied() && belongsTo(runner, capsule)
	})
}

// isOurs tells whether the runner was created for one of our capsules.
func isOurs(runner Runner, capsules []Capsule) bool {
	return slices.ContainsFunc(capsules, func(capsule Capsule) bool {
		return belongsTo(runner, capsule)
	})
}

// belongsTo tells whether the runner's name refers to this capsule.
func belongsTo(runner Runner, capsule Capsule) bool {
	return strings.HasPrefix(runner.Name, RunnerPrefix(capsule.Name))
}

// RunnerPrefix is the start of the names of a capsule's runners. The full name is capsulor-<capsule>-<handle>.
func RunnerPrefix(capsuleName string) string {
	return "capsulor-" + capsuleName + "-"
}
