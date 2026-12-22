// Package decision choisit quoi faire à partir de l'état observé. Il n'appelle ni Forgejo ni Proxmox.
package decision

import (
	"cmp"
	"slices"
)

// AttemptStatus reprend les valeurs du champ `status` de l'API de Forgejo.
type AttemptStatus string

const (
	Waiting AttemptStatus = "waiting"
	Running AttemptStatus = "running"
)

// Config est la partie de la configuration utile à la décision. Labels : ceux que Capsulor traite.
type Config struct {
	Labels []string
}

// Attempt (tentative) est une exécution d'un job. Handle l'identifie de façon unique ; Labels reprend
// le `runs-on` du workflow.
type Attempt struct {
	ID     int64
	Handle string
	Status AttemptStatus
	Labels []string
}

// Capsule est une VM jetable. Handle est la tentative qui lui est confiée, vide s'il n'y en a pas : il vient
// du nom du runner, ou du lancement en cours.
type Capsule struct {
	Name      string
	PoweredOn bool
	Handle    string
}

// isFree dit si la capsule peut recevoir une tentative. Une capsule encore éteinte mais déjà
// choisie (retour à l'état propre en cours) n'est pas libre.
func (c Capsule) isFree() bool {
	return !c.PoweredOn && c.Handle == ""
}

// Observation est l'état lu dans Forgejo et Proxmox au début d'un passage.
type Observation struct {
	Attempts []Attempt
	Capsules []Capsule
}

// Launch (lancement) confie une tentative à une capsule. Il désigne toute la séquence, retour à
// l'état propre compris : demander un allumage seul est impossible.
type Launch struct {
	Capsule string
	Handle  string
}

// Decide associe chaque capsule libre à la plus ancienne tentative en attente et pas encore confiée.
func Decide(config Config, observation Observation) []Launch {
	queue := waitingQueue(config, observation)

	var launches []Launch
	for _, capsule := range observation.Capsules {
		if len(queue) == 0 {
			return launches
		}
		if !capsule.isFree() {
			continue
		}

		next := queue[0]
		queue = queue[1:]
		launches = append(launches, Launch{Capsule: capsule.Name, Handle: next.Handle})
	}
	return launches
}

// waitingQueue (file d'attente) garde les tentatives en attente, destinées à Capsulor et pas encore
// confiées, de la plus ancienne à la plus récente. Une tentative confiée reste « en attente » pour Forgejo jusqu'à ce que
// son job commence.
func waitingQueue(config Config, observation Observation) []Attempt {
	var queue []Attempt
	for _, attempt := range observation.Attempts {
		if attempt.Status == Waiting && isForUs(config, attempt) && !isAssigned(attempt, observation.Capsules) {
			queue = append(queue, attempt)
		}
	}
	slices.SortFunc(queue, func(a, b Attempt) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return queue
}

// isAssigned dit si une capsule détient déjà cette tentative.
func isAssigned(attempt Attempt, capsules []Capsule) bool {
	return slices.ContainsFunc(capsules, func(capsule Capsule) bool {
		return capsule.Handle == attempt.Handle
	})
}

// isForUs dit si Capsulor traite tous les labels de la tentative. Sans aucun label, la réponse est non.
func isForUs(config Config, attempt Attempt) bool {
	for _, label := range attempt.Labels {
		if !slices.Contains(config.Labels, label) {
			return false
		}
	}
	return len(attempt.Labels) > 0
}
