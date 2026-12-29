package cycle

import (
	"time"

	"github.com/Florian418/capsulor/internal/decision"
	"github.com/Florian418/capsulor/internal/forgejo"
)

// memory holds what neither Forgejo nor Proxmox can tell. It is lost when Capsulor restarts: nothing in
// it is needed for safety.
type memory struct {
	occupancies     map[string]*occupancy // by capsule name
	capsuleFailures map[string]failure    // by capsule name
	attemptFailures map[string]failure    // by handle
}

// occupancy tracks an attempt handed to a capsule.
type occupancy struct {
	handle          string
	registration    forgejo.Registration
	recovered       bool // capsule found already powered on, not launched by this process
	recoveredCycles int
	depositedAt     time.Time // zero until the token is deposited
	finishedAt      time.Time // first time the job was seen finished; zero before
}

// ending describes a capsule that has just powered off, with the status of its attempt at that moment.
type ending struct {
	capsule string
	handle  string
	status  decision.AttemptStatus // empty if the job is finished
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

// launched records that a freshly reset capsule has just been powered on for this attempt.
func (m *memory) launched(capsule, handle string, registration forgejo.Registration) {
	m.occupancies[capsule] = &occupancy{handle: handle, registration: registration}
	delete(m.capsuleFailures, capsule)
}

// deposited records when the token was deposited in a launched capsule.
func (m *memory) deposited(capsule string, now time.Time) {
	m.occupancies[capsule].depositedAt = now
}

// awaitsDeposit tells whether the capsule, launched by this process, has not received its token yet.
func (m *memory) awaitsDeposit(capsule string) bool {
	current := m.occupancies[capsule]
	return current != nil && !current.recovered && current.depositedAt.IsZero()
}

// handle returns the attempt handed to a capsule, empty if unknown.
func (m *memory) handle(capsule string) string {
	if current := m.occupancies[capsule]; current != nil {
		return current.handle
	}
	return ""
}

// registration returns the runner of a capsule waiting for its token.
func (m *memory) registration(capsule string) forgejo.Registration {
	return m.occupancies[capsule].registration
}

func (m *memory) capsuleFailed(capsule string, now time.Time) {
	m.capsuleFailures[capsule] = failure{count: m.capsuleFailures[capsule].count + 1, last: now}
}

func (m *memory) attemptFailed(handle string, now time.Time) {
	m.attemptFailures[handle] = failure{count: m.attemptFailures[handle].count + 1, last: now}
}

// complete adds the occupant, the durations and the failures to the observation, and updates the memory.
// It returns the capsules that have just powered off.
func (m *memory) complete(observation *decision.Observation, now time.Time) []ending {
	var endings []ending
	statuses := map[string]decision.AttemptStatus{}
	for _, attempt := range observation.Attempts {
		statuses[attempt.Handle] = attempt.Status
	}

	for i := range observation.Capsules {
		capsule := &observation.Capsules[i]
		if capsule.PoweredOn {
			m.followOccupied(capsule, observation.ForgejoOK, statuses, now)
		} else if observation.ForgejoOK {
			endings = append(endings, m.release(capsule.Name, statuses, now)...)
		}
		capsule.Failures = m.capsuleFailures[capsule.Name].since(now)
	}

	if !observation.ForgejoOK {
		return endings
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
	return endings
}

// followOccupied updates the tracking of a powered-on capsule, then copies it into the observation.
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

// update applies the attempt status given by Forgejo; empty means finished.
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

// release forgets the occupant of a powered-off capsule. If its attempt is still waiting, this launch
// failed, whatever the reason. The result is empty if the capsule had no occupant.
func (m *memory) release(capsule string, statuses map[string]decision.AttemptStatus, now time.Time) []ending {
	previous := m.occupancies[capsule]
	if previous == nil {
		return nil
	}
	status := statuses[previous.handle]
	if !previous.recovered && status == decision.Waiting {
		m.attemptFailed(previous.handle, now)
	}
	delete(m.occupancies, capsule)
	return []ending{{capsule: capsule, handle: previous.handle, status: status}}
}

func (f failure) since(now time.Time) decision.Failures {
	return decision.Failures{Count: f.count, SinceLast: elapsed(f.last, now)}
}

// elapsed returns the time since a moment, or zero if it never happened.
func elapsed(moment, now time.Time) time.Duration {
	if moment.IsZero() {
		return 0
	}
	return now.Sub(moment)
}
