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

// Attempt (tentative) est une exécution d'un job. Handle l'identifie de façon unique.
type Attempt struct {
	ID     int64
	Handle string
	Status AttemptStatus
}

// Capsule est une VM jetable. Éteinte, elle est libre.
type Capsule struct {
	Name      string
	PoweredOn bool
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

// Decide associe chaque capsule libre à la plus ancienne tentative encore en attente.
func Decide(observation Observation) []Launch {
	queue := waitingQueue(observation.Attempts)

	var launches []Launch
	for _, capsule := range observation.Capsules {
		if len(queue) == 0 {
			break
		}
		if capsule.PoweredOn {
			continue
		}

		next := queue[0]
		queue = queue[1:]
		launches = append(launches, Launch{Capsule: capsule.Name, Handle: next.Handle})
	}
	return launches
}

// waitingQueue (file d'attente) garde les tentatives en attente, de la plus ancienne à la plus récente.
func waitingQueue(attempts []Attempt) []Attempt {
	var queue []Attempt
	for _, attempt := range attempts {
		if attempt.Status == Waiting {
			queue = append(queue, attempt)
		}
	}
	slices.SortFunc(queue, func(a, b Attempt) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return queue
}
