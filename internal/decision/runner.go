package decision

import (
	"slices"
	"strings"
)

// Runner est un exécuteur de jobs inscrit dans Forgejo.
type Runner struct {
	ID             int64
	Name           string
	Labels         []string
	Ephemeral      bool // ne sert que pour un seul job
	InOrganization bool // inscrit dans l'organisation de Capsulor, et non pour toute l'instance ou un seul dépôt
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

// findOrphanRunners donne les runners oubliés : créés par Capsulor, pour une capsule qui ne travaille plus.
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

// isInUse dit si une capsule occupée peut utiliser ce runner. Toutes sont vérifiées : le runner de
// « capsule-1-bis » semble aussi appartenir à « capsule-1 ».
func isInUse(runner Runner, capsules []Capsule) bool {
	return slices.ContainsFunc(capsules, func(capsule Capsule) bool {
		return capsule.isOccupied() && belongsTo(runner, capsule)
	})
}

// isOurs dit si le runner a été créé pour une de nos capsules.
func isOurs(runner Runner, capsules []Capsule) bool {
	return slices.ContainsFunc(capsules, func(capsule Capsule) bool {
		return belongsTo(runner, capsule)
	})
}

// belongsTo dit si le nom du runner désigne cette capsule.
func belongsTo(runner Runner, capsule Capsule) bool {
	return strings.HasPrefix(runner.Name, RunnerPrefix(capsule.Name))
}

// RunnerPrefix est le début du nom des runners d'une capsule. Le nom complet est capsulor-<capsule>-<handle>.
func RunnerPrefix(capsuleName string) string {
	return "capsulor-" + capsuleName + "-"
}
