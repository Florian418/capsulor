package decision

import (
	"slices"
	"strings"
)

// Runner est un exécuteur de jobs inscrit dans Forgejo.
type Runner struct {
	Name   string
	Labels []string
}

// findConflicts donne les runners étrangers qui portent un label réservé à Capsulor. Ils pourraient
// prendre un job destiné à une capsule.
func findConflicts(config Config, observation Observation) []string {
	var conflicts []string
	for _, runner := range observation.Runners {
		if sharesLabel(runner, config.Labels) && !isOurs(runner, observation.Capsules) {
			conflicts = append(conflicts, runner.Name)
		}
	}
	return conflicts
}

// sharesLabel dit si le runner porte au moins un de ces labels.
func sharesLabel(runner Runner, labels []string) bool {
	return slices.ContainsFunc(runner.Labels, func(label string) bool {
		return slices.Contains(labels, label)
	})
}

// isOurs dit si le runner a été créé pour une de nos capsules : son nom est capsulor-<capsule>-<handle>.
func isOurs(runner Runner, capsules []Capsule) bool {
	return slices.ContainsFunc(capsules, func(capsule Capsule) bool {
		return strings.HasPrefix(runner.Name, "capsulor-"+capsule.Name+"-")
	})
}
