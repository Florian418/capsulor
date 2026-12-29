package cycle

import (
	"reflect"
	"testing"
	"time"

	"github.com/Florian418/capsulor/internal/decision"
	"github.com/Florian418/capsulor/internal/forgejo"
)

var start = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

// seen builds the observation of a single capsule, with the attempt "handle-a" in this status. An empty
// status means that Forgejo no longer lists it.
func seen(capsule decision.Capsule, status decision.AttemptStatus) decision.Observation {
	observation := decision.Observation{ForgejoOK: true, ProxmoxOK: true, Capsules: []decision.Capsule{capsule}}
	if status != "" {
		observation.Attempts = []decision.Attempt{{ID: 1, Handle: "handle-a", Status: status}}
	}
	return observation
}

func forgejoSilent(capsule decision.Capsule) decision.Observation {
	return decision.Observation{ProxmoxOK: true, Capsules: []decision.Capsule{capsule}}
}

// complete passes an observation through the memory and returns its first capsule.
func complete(m *memory, observation decision.Observation, after time.Duration) decision.Capsule {
	m.complete(&observation, start.Add(after))
	return observation.Capsules[0]
}

var (
	off      = decision.Capsule{Name: "capsule-1"}
	on       = decision.Capsule{Name: "capsule-1", PoweredOn: true}
	onNamedA = decision.Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-a"}
)

func TestMemoryFollowsLaunch(t *testing.T) {
	m := newMemory()
	m.launched("capsule-1", "handle-a", forgejo.Registration{})

	got := complete(m, seen(on, decision.Waiting), 5*time.Second)
	if want := onNamedA; !reflect.DeepEqual(got, want) {
		t.Errorf("before the deposit: got %+v, want %+v", got, want)
	}

	m.deposited("capsule-1", start.Add(10*time.Second))
	got = complete(m, seen(on, decision.Waiting), 30*time.Second)
	want := onNamedA
	want.SinceDeposit = 20 * time.Second
	if !reflect.DeepEqual(got, want) {
		t.Errorf("after the deposit: got %+v, want %+v", got, want)
	}
}

func TestMemoryPrefersLaunchToRunnerName(t *testing.T) {
	m := newMemory()
	m.launched("capsule-1", "handle-b", forgejo.Registration{})
	if got := complete(m, seen(onNamedA, decision.Running), 0); got.Handle != "handle-b" {
		t.Errorf("occupant %q, want the one from the launch", got.Handle)
	}
}

func TestMemoryTimesTheEnd(t *testing.T) {
	m := newMemory()
	m.launched("capsule-1", "handle-a", forgejo.Registration{})

	steps := []struct {
		name        string
		observation decision.Observation
		after       time.Duration
		want        time.Duration
	}{
		{name: "running", observation: seen(on, decision.Running), after: 10 * time.Second},
		{name: "Forgejo silent: no way to know if the job is finished", observation: forgejoSilent(on), after: 20 * time.Second},
		{name: "finished, seen for the first time", observation: seen(on, ""), after: 30 * time.Second},
		{name: "finished for 40 seconds", observation: seen(on, ""), after: 70 * time.Second, want: 40 * time.Second},
	}
	for _, step := range steps {
		if got := complete(m, step.observation, step.after); got.SinceFinished != step.want {
			t.Errorf("%s: got %v, want %v", step.name, got.SinceFinished, step.want)
		}
	}
}

func TestMemoryRecoversCapsule(t *testing.T) {
	m := newMemory()
	steps := []struct {
		name        string
		observation decision.Observation
		wantHandle  string
		wantCycles  int
	}{
		{name: "Forgejo silent: occupant still unknown", observation: forgejoSilent(on)},
		{name: "first waiting cycle", observation: seen(onNamedA, decision.Waiting), wantHandle: "handle-a", wantCycles: 1},
		{name: "Forgejo silent: do not count this cycle", observation: forgejoSilent(on), wantHandle: "handle-a", wantCycles: 1},
		{name: "second waiting cycle", observation: seen(onNamedA, decision.Waiting), wantHandle: "handle-a", wantCycles: 2},
		{name: "the job has started", observation: seen(onNamedA, decision.Running), wantHandle: "handle-a"},
		{name: "job finished, runner gone: remember the occupant", observation: seen(on, ""), wantHandle: "handle-a"},
	}
	for i, step := range steps {
		got := complete(m, step.observation, time.Duration(i)*10*time.Second)
		if got.Handle != step.wantHandle || got.RecoveredCycles != step.wantCycles {
			t.Errorf("%s: got %q and %d, want %q and %d", step.name, got.Handle, got.RecoveredCycles, step.wantHandle, step.wantCycles)
		}
	}
}

func TestMemoryKeepsUnknownOccupantUnknown(t *testing.T) {
	m := newMemory()
	complete(m, seen(on, decision.Waiting), 0)
	if got := complete(m, seen(on, decision.Waiting), 10*time.Second); !reflect.DeepEqual(got, on) {
		t.Errorf("got %+v, want %+v", got, on)
	}
}

func TestMemoryForgetsStoppedCapsule(t *testing.T) {
	m := newMemory()
	m.launched("capsule-1", "handle-a", forgejo.Registration{})
	m.deposited("capsule-1", start)
	if got := complete(m, seen(off, ""), 10*time.Second); !reflect.DeepEqual(got, off) {
		t.Errorf("capsule off: got %+v, want %+v", got, off)
	}
	if got := complete(m, seen(on, ""), 20*time.Second); !reflect.DeepEqual(got, on) {
		t.Errorf("powered on again by someone else: got %+v, want %+v", got, on)
	}
}

// failures returns the failures of "handle-a" after an observation.
func failures(m *memory, observation decision.Observation, after time.Duration) decision.Failures {
	m.complete(&observation, start.Add(after))
	return observation.Attempts[0].Failures
}

func TestMemoryCountsAttemptFailures(t *testing.T) {
	m := newMemory()
	m.launched("capsule-1", "handle-a", forgejo.Registration{})

	// Forgejo is silent when the VM powers off: the failure is judged at its next answer.
	complete(m, forgejoSilent(off), 10*time.Second)

	got := failures(m, seen(off, decision.Waiting), 20*time.Second)
	if want := (decision.Failures{Count: 1}); got != want {
		t.Errorf("VM off, job still waiting: got %+v, want %+v (P8)", got, want)
	}
	got = failures(m, seen(off, decision.Waiting), 50*time.Second)
	if want := (decision.Failures{Count: 1, SinceLast: 30 * time.Second}); got != want {
		t.Errorf("a single launch counts only once: got %+v, want %+v", got, want)
	}

	m.launched("capsule-1", "handle-a", forgejo.Registration{})
	got = failures(m, seen(off, decision.Waiting), 90*time.Second)
	if want := (decision.Failures{Count: 2}); got != want {
		t.Errorf("second failure: got %+v, want %+v", got, want)
	}

	complete(m, seen(off, ""), 100*time.Second)
	if len(m.attemptFailures) != 0 {
		t.Errorf("attempt gone from Forgejo: its failures should be forgotten, left %v", m.attemptFailures)
	}
}

func TestMemoryKeepsFailuresWhileForgejoSilent(t *testing.T) {
	m := newMemory()
	m.attemptFailed("handle-a", start)
	complete(m, forgejoSilent(off), 10*time.Second)
	got := failures(m, seen(off, decision.Waiting), 20*time.Second)
	if want := (decision.Failures{Count: 1, SinceLast: 20 * time.Second}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestMemoryNoFailure(t *testing.T) {
	t.Run("the job started before the power-off", func(t *testing.T) {
		m := newMemory()
		m.launched("capsule-1", "handle-a", forgejo.Registration{})
		if got := failures(m, seen(off, decision.Running), time.Minute); got.Count != 0 {
			t.Errorf("got %+v, want no failure", got)
		}
	})
	t.Run("capsule found after a restart: start again at once (P6)", func(t *testing.T) {
		m := newMemory()
		complete(m, seen(onNamedA, decision.Waiting), 0)
		if got := failures(m, seen(off, decision.Waiting), time.Minute); got.Count != 0 {
			t.Errorf("got %+v, want no failure", got)
		}
	})
}

func TestMemoryCapsuleFailures(t *testing.T) {
	m := newMemory()
	m.capsuleFailed("capsule-1", start)
	m.capsuleFailed("capsule-1", start.Add(10*time.Second))
	got := complete(m, seen(off, ""), 40*time.Second)
	if want := (decision.Failures{Count: 2, SinceLast: 30 * time.Second}); got.Failures != want {
		t.Errorf("got %+v, want %+v (P1)", got.Failures, want)
	}

	m.launched("capsule-1", "handle-a", forgejo.Registration{})
	if got := complete(m, seen(on, decision.Waiting), 50*time.Second); got.Failures.Count != 0 {
		t.Errorf("successful launch: the failures should be forgotten, got %+v", got.Failures)
	}
}
