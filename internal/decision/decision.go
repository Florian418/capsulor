// Package decision choisit quoi faire à partir de l'état observé. Il n'appelle ni Forgejo ni Proxmox.
package decision

import (
	"cmp"
	"slices"
	"time"
)

// AttemptStatus reprend les valeurs du champ `status` de l'API de Forgejo.
type AttemptStatus string

const (
	Waiting AttemptStatus = "waiting"
	Running AttemptStatus = "running"
)

// maxRecoveredCycles est le nombre de passages après lequel une capsule retrouvée allumée, dont le job
// attend encore, est abandonnée. Un seul ne suffit pas : le job est peut-être sur le point de commencer.
const maxRecoveredCycles = 2

// Config est la partie de la configuration utile à la décision.
type Config struct {
	Labels         []string      // labels que Capsulor traite
	MaxStartup     time.Duration // délai laissé à la VM pour démarrer et recevoir son jeton
	MaxWait        time.Duration // délai laissé au job pour commencer, après le dépôt du jeton
	MaxJobDuration time.Duration // durée maximale d'un job, comptée depuis l'allumage
	MaxShutdown    time.Duration // délai laissé à la VM pour s'éteindre seule après son job
}

// Attempt (tentative) est une exécution d'un job. Handle l'identifie de façon unique ; Labels reprend
// le `runs-on` du workflow.
type Attempt struct {
	ID       int64
	Handle   string
	Status   AttemptStatus
	Labels   []string
	Failures Failures // démarrages ratés de cette tentative
}

// Capsule est une VM jetable. Handle vient du lancement en cours ou, si la capsule est allumée, du nom de
// son runner. Le runner oublié d'une capsule éteinte ne compte pas : elle est libre.
type Capsule struct {
	Name          string
	PoweredOn     bool
	Handle        string        // tentative confiée ; vide sinon
	Uptime        time.Duration // temps écoulé depuis l'allumage
	SinceDeposit  time.Duration // temps écoulé depuis le dépôt du jeton ; zéro avant, ou si Capsulor a redémarré
	SinceFinished time.Duration // temps écoulé depuis que la tentative n'est plus ni en attente ni en cours ; zéro avant
	Failures      Failures      // retours à l'état propre ratés sur cette capsule

	// RecoveredCycles compte les passages de suite où la tentative est encore en attente, pour une capsule
	// déjà allumée au démarrage de Capsulor ; zéro si Capsulor l'a lancée lui-même depuis.
	RecoveredCycles int
}

// isOccupied dit si la capsule travaille, ou se prépare à le faire.
func (c Capsule) isOccupied() bool {
	return c.PoweredOn || c.Handle != ""
}

// isFree dit si la capsule peut recevoir une tentative. Une capsule encore éteinte mais déjà
// choisie (retour à l'état propre en cours) n'est pas libre, ni celle qui vient d'échouer.
func (c Capsule) isFree() bool {
	return !c.isOccupied() && !c.Failures.mustWait()
}

// Observation est l'état lu dans Forgejo et Proxmox au début d'un passage. ForgejoOK et ProxmoxOK
// disent si chacun a répondu : sans réponse, une liste vide ne veut rien dire.
type Observation struct {
	ForgejoOK bool
	ProxmoxOK bool
	Attempts  []Attempt
	Capsules  []Capsule
	Runners   []Runner // tous les runners que Forgejo peut faire travailler pour l'organisation
}

// Launch (lancement) confie une tentative à une capsule. Il désigne toute la séquence, retour à
// l'état propre compris : demander un allumage seul est impossible.
type Launch struct {
	Capsule string
	Handle  string
}

// StopReason (raison de l'arrêt) est destinée aux journaux.
type StopReason string

const (
	KeepRunning   StopReason = ""
	NoOccupant    StopReason = "aucun occupant connu"
	StartupFailed StopReason = "la VM n'a pas démarré à temps"
	NeverStarted  StopReason = "le job n'a pas commencé à temps"
	TooLong       StopReason = "durée maximale dépassée"
	NotShutDown   StopReason = "job fini, VM restée allumée"
	Interrupted   StopReason = "lancement interrompu par un redémarrage de Capsulor"
)

// Stop (arrêt) demande d'éteindre une capsule et de supprimer son runner s'il existe encore.
type Stop struct {
	Capsule string
	Reason  StopReason
}

// Decision est la réponse complète pour un passage.
type Decision struct {
	Launches      []Launch
	Stops         []Stop
	Conflicts     []string // noms des runners étrangers qui portent un label de Capsulor
	OrphanRunners []int64  // identifiants des runners à supprimer : leur capsule ne travaille plus
}

// Decide choisit les capsules à lancer, celles à arrêter et les runners à supprimer. Sans réponse de
// Proxmox, l'état des capsules est inconnu : ne rien faire.
func Decide(config Config, observation Observation) Decision {
	if !observation.ProxmoxOK {
		return Decision{}
	}
	return Decision{
		Launches:      chooseLaunches(config, observation),
		Stops:         chooseStops(config, observation),
		Conflicts:     findConflicts(config, observation),
		OrphanRunners: findOrphanRunners(observation),
	}
}

// chooseStops passe en revue les capsules allumées.
func chooseStops(config Config, observation Observation) []Stop {
	var stops []Stop
	for _, capsule := range observation.Capsules {
		if !capsule.PoweredOn {
			continue
		}
		reason := stopReason(config, capsule, observation)
		if reason != KeepRunning {
			stops = append(stops, Stop{Capsule: capsule.Name, Reason: reason})
		}
	}
	return stops
}

// stopReason dit pourquoi arrêter une capsule allumée, ou KeepRunning s'il faut la laisser travailler.
// Sans réponse de Forgejo, seule la durée maximale compte : l'occupant et l'état du job sont inconnus.
func stopReason(config Config, capsule Capsule, observation Observation) StopReason {
	if capsule.Uptime >= config.MaxJobDuration {
		return TooLong
	}
	if !observation.ForgejoOK {
		return KeepRunning
	}
	if capsule.Handle == "" {
		return NoOccupant
	}

	switch statusOf(capsule.Handle, observation.Attempts) {
	case Waiting:
		if capsule.RecoveredCycles >= maxRecoveredCycles {
			return Interrupted
		}
		if capsule.RecoveredCycles > 0 {
			return KeepRunning // moment du dépôt oublié : les deux délais suivants n'ont plus de sens
		}
		if capsule.SinceDeposit == 0 && capsule.Uptime >= config.MaxStartup {
			return StartupFailed
		}
		if capsule.SinceDeposit >= config.MaxWait {
			return NeverStarted
		}
	case Running:
		return KeepRunning
	default:
		if capsule.SinceFinished >= config.MaxShutdown {
			return NotShutDown
		}
	}
	return KeepRunning
}

// statusOf donne l'état d'une tentative dans la liste de Forgejo, vide si elle n'y figure plus.
func statusOf(handle string, attempts []Attempt) AttemptStatus {
	for _, attempt := range attempts {
		if attempt.Handle == handle {
			return attempt.Status
		}
	}
	return ""
}

// chooseLaunches associe chaque capsule libre à la plus ancienne tentative en attente et pas encore confiée.
func chooseLaunches(config Config, observation Observation) []Launch {
	if !observation.ForgejoOK {
		return nil
	}
	if len(findConflicts(config, observation)) > 0 {
		return nil
	}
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
// confiées, de la plus ancienne à la plus récente. Une tentative confiée reste « en attente » pour
// Forgejo jusqu'à ce que son job commence. Une tentative qui vient d'échouer laisse passer les suivantes.
func waitingQueue(config Config, observation Observation) []Attempt {
	var queue []Attempt
	for _, attempt := range observation.Attempts {
		isCandidate := attempt.Status == Waiting && isForUs(config, attempt)
		isAvailable := !isAssigned(attempt, observation.Capsules) && !attempt.Failures.mustWait()
		if isCandidate && isAvailable {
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
