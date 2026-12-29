// Package decision chooses what to do from the observed state. It calls neither Forgejo nor Proxmox.
package decision

import (
	"cmp"
	"slices"
	"time"
)

// AttemptStatus uses the values of the `status` field of the Forgejo API.
type AttemptStatus string

const (
	Waiting AttemptStatus = "waiting"
	Running AttemptStatus = "running"
)

// maxRecoveredCycles is the number of cycles after which a capsule found powered on, whose job is still
// waiting, is given up. One is not enough: the job may be about to start.
const maxRecoveredCycles = 2

// Config is the part of the configuration the decision needs.
type Config struct {
	Labels         []string      // labels handled by Capsulor
	MaxStartup     time.Duration // time allowed for the VM to boot and receive its token
	MaxWait        time.Duration // time allowed for the job to start, once the token is deposited
	MaxJobDuration time.Duration // maximum duration of a job, counted from power-on
	MaxShutdown    time.Duration // time allowed for the VM to power off by itself after its job
}

// Attempt is one execution of a job. Handle identifies it uniquely; Labels is the workflow's
// `runs-on`.
type Attempt struct {
	ID       int64
	Handle   string
	Status   AttemptStatus
	Labels   []string
	Failures Failures // failed starts of this attempt
}

// Capsule is a disposable VM. Handle comes from the launch in progress or, if the capsule is powered on,
// from its runner's name. The orphan runner of a powered-off capsule does not count: the capsule is free.
type Capsule struct {
	Name          string
	PoweredOn     bool
	Handle        string        // attempt handed over; empty otherwise
	Uptime        time.Duration // time since power-on
	SinceDeposit  time.Duration // time since the token was deposited; zero before, or if Capsulor restarted
	SinceFinished time.Duration // time since the attempt stopped being waiting or running; zero before
	Failures      Failures      // failed rollbacks to the clean state on this capsule

	// RecoveredCycles counts the consecutive cycles in which the attempt is still waiting, for a capsule
	// already powered on when Capsulor started; zero once Capsulor has launched it itself.
	RecoveredCycles int
}

// isOccupied tells whether the capsule is working, or getting ready to.
func (c Capsule) isOccupied() bool {
	return c.PoweredOn || c.Handle != ""
}

// isFree tells whether the capsule can receive an attempt. A capsule still powered off but already
// chosen (rollback in progress) is not free, nor is one that has just failed.
func (c Capsule) isFree() bool {
	return !c.isOccupied() && !c.Failures.mustWait()
}

// Observation is the state read from Forgejo and Proxmox at the start of a cycle. ForgejoOK and ProxmoxOK
// tell whether each one answered: without an answer, an empty list means nothing.
type Observation struct {
	ForgejoOK bool
	ProxmoxOK bool
	Attempts  []Attempt
	Capsules  []Capsule
	Runners   []Runner // all the runners Forgejo can use for the organization
}

// Launch hands an attempt to a capsule. It stands for the whole sequence, rollback to the clean state
// included: asking for a power-on alone is impossible.
type Launch struct {
	Capsule string
	Handle  string
}

// StopReason is meant for the logs.
type StopReason string

const (
	KeepRunning   StopReason = ""
	NoOccupant    StopReason = "no known occupant"
	StartupFailed StopReason = "the VM did not boot in time"
	NeverStarted  StopReason = "the job did not start in time"
	TooLong       StopReason = "maximum duration exceeded"
	NotShutDown   StopReason = "job finished, VM still powered on"
	Interrupted   StopReason = "launch interrupted by a Capsulor restart"
)

// Stop asks to power off a capsule. Its runner then becomes an orphan runner.
type Stop struct {
	Capsule string
	Reason  StopReason
}

// Decision is the complete answer for one cycle.
type Decision struct {
	Launches      []Launch
	Stops         []Stop
	Conflicts     []string // names of the foreign runners that have one of Capsulor's labels
	OrphanRunners []int64  // IDs of the runners to delete: their capsule is no longer working
}

// Decide chooses the capsules to launch, those to stop and the runners to delete. Without an answer from
// Proxmox, the state of the capsules is unknown: do nothing.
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

// chooseStops goes through the powered-on capsules.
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

// stopReason tells why to stop a powered-on capsule, or KeepRunning to let it work. Without an answer
// from Forgejo, only the maximum duration counts: the occupant and the job status are unknown.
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
			return KeepRunning // deposit time forgotten: the next two delays no longer make sense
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

// statusOf returns the status of an attempt in Forgejo's list, empty if it is no longer there.
func statusOf(handle string, attempts []Attempt) AttemptStatus {
	for _, attempt := range attempts {
		if attempt.Handle == handle {
			return attempt.Status
		}
	}
	return ""
}

// chooseLaunches pairs each free capsule with the oldest attempt waiting and not handed over yet.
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

// waitingQueue keeps the attempts that are waiting, meant for Capsulor and not handed over yet, from the
// oldest to the newest. An attempt handed over stays "waiting" for Forgejo until its job starts. An
// attempt that has just failed lets the next ones go first.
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

// isAssigned tells whether a capsule already holds this attempt.
func isAssigned(attempt Attempt, capsules []Capsule) bool {
	return slices.ContainsFunc(capsules, func(capsule Capsule) bool {
		return capsule.Handle == attempt.Handle
	})
}

// isForUs tells whether Capsulor handles all the labels of the attempt. Without any label, it does not.
func isForUs(config Config, attempt Attempt) bool {
	for _, label := range attempt.Labels {
		if !slices.Contains(config.Labels, label) {
			return false
		}
	}
	return len(attempt.Labels) > 0
}
