package cycle

import (
	"time"

	"capsulor/internal/decision"
	"capsulor/internal/forgejo"
)

// memory retient ce que ni Forgejo ni Proxmox ne disent. Elle disparaît si Capsulor redémarre : rien de
// ce qu'elle contient n'est nécessaire à la sécurité.
type memory struct {
	occupancies     map[string]*occupancy // par nom de capsule
	capsuleFailures map[string]failure    // par nom de capsule
	attemptFailures map[string]failure    // par handle
}

// occupancy (occupation) suit une tentative confiée à une capsule.
type occupancy struct {
	handle          string
	registration    forgejo.Registration
	recovered       bool // capsule trouvée déjà allumée, et non lancée par ce processus
	recoveredCycles int
	depositedAt     time.Time // zéro tant que le jeton n'est pas déposé
	finishedAt      time.Time // première observation de la fin du job ; zéro avant
}

type failure struct {
	count int
	last  time.Time
}

func newMemory() *memory {
	return &memory{
		occupancies:     map[string]*occupancy{},
		capsuleFailures: map[string]failure{},
		attemptFailures: map[string]failure{},
	}
}

// launched note qu'une capsule remise à neuf vient d'être allumée pour cette tentative.
func (m *memory) launched(capsule, handle string, registration forgejo.Registration) {
	m.occupancies[capsule] = &occupancy{handle: handle, registration: registration}
	delete(m.capsuleFailures, capsule)
}

// deposited note l'heure du dépôt du jeton dans une capsule lancée.
func (m *memory) deposited(capsule string, now time.Time) {
	m.occupancies[capsule].depositedAt = now
}

// awaitsDeposit dit si la capsule, lancée par ce processus, n'a pas encore reçu son jeton.
func (m *memory) awaitsDeposit(capsule string) bool {
	current := m.occupancies[capsule]
	return current != nil && !current.recovered && current.depositedAt.IsZero()
}

// handle donne la tentative confiée à une capsule, vide si elle est inconnue.
func (m *memory) handle(capsule string) string {
	if current := m.occupancies[capsule]; current != nil {
		return current.handle
	}
	return ""
}

// registration donne le runner d'une capsule qui attend son jeton.
func (m *memory) registration(capsule string) forgejo.Registration {
	return m.occupancies[capsule].registration
}

func (m *memory) capsuleFailed(capsule string, now time.Time) {
	m.capsuleFailures[capsule] = failure{count: m.capsuleFailures[capsule].count + 1, last: now}
}

func (m *memory) attemptFailed(handle string, now time.Time) {
	m.attemptFailures[handle] = failure{count: m.attemptFailures[handle].count + 1, last: now}
}

// complete ajoute à l'observation l'occupant, les durées et les échecs, et met la mémoire à jour.
func (m *memory) complete(observation *decision.Observation, now time.Time) {
	statuses := map[string]decision.AttemptStatus{}
	for _, attempt := range observation.Attempts {
		statuses[attempt.Handle] = attempt.Status
	}

	for i := range observation.Capsules {
		capsule := &observation.Capsules[i]
		if capsule.PoweredOn {
			m.followOccupied(capsule, observation.ForgejoOK, statuses, now)
		} else if observation.ForgejoOK {
			m.release(capsule.Name, statuses, now)
		}
		capsule.Failures = m.capsuleFailures[capsule.Name].since(now)
	}

	if !observation.ForgejoOK {
		return
	}
	for handle := range m.attemptFailures {
		if statuses[handle] == "" {
			delete(m.attemptFailures, handle)
		}
	}
	for i := range observation.Attempts {
		attempt := &observation.Attempts[i]
		attempt.Failures = m.attemptFailures[attempt.Handle].since(now)
	}
}

// followOccupied met à jour le suivi d'une capsule allumée, puis le recopie dans l'observation.
func (m *memory) followOccupied(capsule *decision.Capsule, forgejoOK bool, statuses map[string]decision.AttemptStatus, now time.Time) {
	current := m.occupancies[capsule.Name]
	if current == nil {
		if capsule.Handle == "" {
			return
		}
		current = &occupancy{handle: capsule.Handle, recovered: true}
		m.occupancies[capsule.Name] = current
	}

	if forgejoOK {
		current.update(statuses[current.handle], now)
	}

	capsule.Handle = current.handle
	capsule.RecoveredCycles = current.recoveredCycles
	capsule.SinceDeposit = elapsed(current.depositedAt, now)
	capsule.SinceFinished = elapsed(current.finishedAt, now)
}

// update tient compte de l'état de la tentative donné par Forgejo ; vide, elle est finie.
func (o *occupancy) update(status decision.AttemptStatus, now time.Time) {
	if o.recovered && status == decision.Waiting {
		o.recoveredCycles++
	} else {
		o.recoveredCycles = 0
	}
	if status == "" && o.finishedAt.IsZero() {
		o.finishedAt = now
	}
}

// release oublie l'occupant d'une capsule éteinte. Si sa tentative attend encore, ce lancement a échoué,
// quelle qu'en soit la raison.
func (m *memory) release(capsule string, statuses map[string]decision.AttemptStatus, now time.Time) {
	previous := m.occupancies[capsule]
	if previous == nil {
		return
	}
	if !previous.recovered && statuses[previous.handle] == decision.Waiting {
		m.attemptFailed(previous.handle, now)
	}
	delete(m.occupancies, capsule)
}

func (f failure) since(now time.Time) decision.Failures {
	return decision.Failures{Count: f.count, SinceLast: elapsed(f.last, now)}
}

// elapsed donne le temps écoulé depuis un moment, ou zéro s'il n'a pas eu lieu.
func elapsed(moment, now time.Time) time.Duration {
	if moment.IsZero() {
		return 0
	}
	return now.Sub(moment)
}
