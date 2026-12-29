package cycle

import (
	"reflect"
	"testing"
	"time"

	"github.com/Florian418/capsulor/internal/decision"
	"github.com/Florian418/capsulor/internal/forgejo"
)

var start = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

// seen fabrique l'observation d'une seule capsule, avec la tentative « handle-a » dans cet état. Un état
// vide veut dire que Forgejo ne la liste plus.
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

// complete fait passer une observation par la mémoire et rend sa première capsule.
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
		t.Errorf("avant le dépôt : obtenu %+v, attendu %+v", got, want)
	}

	m.deposited("capsule-1", start.Add(10*time.Second))
	got = complete(m, seen(on, decision.Waiting), 30*time.Second)
	want := onNamedA
	want.SinceDeposit = 20 * time.Second
	if !reflect.DeepEqual(got, want) {
		t.Errorf("après le dépôt : obtenu %+v, attendu %+v", got, want)
	}
}

func TestMemoryPrefersLaunchToRunnerName(t *testing.T) {
	m := newMemory()
	m.launched("capsule-1", "handle-b", forgejo.Registration{})
	if got := complete(m, seen(onNamedA, decision.Running), 0); got.Handle != "handle-b" {
		t.Errorf("occupant %q, attendu celui du lancement", got.Handle)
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
		{name: "en cours", observation: seen(on, decision.Running), after: 10 * time.Second},
		{name: "Forgejo muet : on ne sait pas si le job est fini", observation: forgejoSilent(on), after: 20 * time.Second},
		{name: "fini, vu pour la première fois", observation: seen(on, ""), after: 30 * time.Second},
		{name: "fini depuis 40 secondes", observation: seen(on, ""), after: 70 * time.Second, want: 40 * time.Second},
	}
	for _, step := range steps {
		if got := complete(m, step.observation, step.after); got.SinceFinished != step.want {
			t.Errorf("%s : obtenu %v, attendu %v", step.name, got.SinceFinished, step.want)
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
		{name: "Forgejo muet : occupant encore inconnu", observation: forgejoSilent(on)},
		{name: "premier passage en attente", observation: seen(onNamedA, decision.Waiting), wantHandle: "handle-a", wantCycles: 1},
		{name: "Forgejo muet : ne pas compter ce passage", observation: forgejoSilent(on), wantHandle: "handle-a", wantCycles: 1},
		{name: "deuxième passage en attente", observation: seen(onNamedA, decision.Waiting), wantHandle: "handle-a", wantCycles: 2},
		{name: "le job a commencé", observation: seen(onNamedA, decision.Running), wantHandle: "handle-a"},
		{name: "job fini, runner disparu : se souvenir de l'occupant", observation: seen(on, ""), wantHandle: "handle-a"},
	}
	for i, step := range steps {
		got := complete(m, step.observation, time.Duration(i)*10*time.Second)
		if got.Handle != step.wantHandle || got.RecoveredCycles != step.wantCycles {
			t.Errorf("%s : obtenu %q et %d, attendu %q et %d", step.name, got.Handle, got.RecoveredCycles, step.wantHandle, step.wantCycles)
		}
	}
}

func TestMemoryKeepsUnknownOccupantUnknown(t *testing.T) {
	m := newMemory()
	complete(m, seen(on, decision.Waiting), 0)
	if got := complete(m, seen(on, decision.Waiting), 10*time.Second); !reflect.DeepEqual(got, on) {
		t.Errorf("obtenu %+v, attendu %+v", got, on)
	}
}

func TestMemoryForgetsStoppedCapsule(t *testing.T) {
	m := newMemory()
	m.launched("capsule-1", "handle-a", forgejo.Registration{})
	m.deposited("capsule-1", start)
	if got := complete(m, seen(off, ""), 10*time.Second); !reflect.DeepEqual(got, off) {
		t.Errorf("capsule éteinte : obtenu %+v, attendu %+v", got, off)
	}
	if got := complete(m, seen(on, ""), 20*time.Second); !reflect.DeepEqual(got, on) {
		t.Errorf("rallumée par quelqu'un d'autre : obtenu %+v, attendu %+v", got, on)
	}
}

// failures donne les échecs de « handle-a » après une observation.
func failures(m *memory, observation decision.Observation, after time.Duration) decision.Failures {
	m.complete(&observation, start.Add(after))
	return observation.Attempts[0].Failures
}

func TestMemoryCountsAttemptFailures(t *testing.T) {
	m := newMemory()
	m.launched("capsule-1", "handle-a", forgejo.Registration{})

	// Forgejo est muet quand la VM s'éteint : l'échec se juge à sa prochaine réponse.
	complete(m, forgejoSilent(off), 10*time.Second)

	got := failures(m, seen(off, decision.Waiting), 20*time.Second)
	if want := (decision.Failures{Count: 1}); got != want {
		t.Errorf("VM éteinte, job toujours en attente : obtenu %+v, attendu %+v (P8)", got, want)
	}
	got = failures(m, seen(off, decision.Waiting), 50*time.Second)
	if want := (decision.Failures{Count: 1, SinceLast: 30 * time.Second}); got != want {
		t.Errorf("un seul lancement compte une seule fois : obtenu %+v, attendu %+v", got, want)
	}

	m.launched("capsule-1", "handle-a", forgejo.Registration{})
	got = failures(m, seen(off, decision.Waiting), 90*time.Second)
	if want := (decision.Failures{Count: 2}); got != want {
		t.Errorf("deuxième échec : obtenu %+v, attendu %+v", got, want)
	}

	complete(m, seen(off, ""), 100*time.Second)
	if len(m.attemptFailures) != 0 {
		t.Errorf("tentative disparue de Forgejo : ses échecs devraient être oubliés, reste %v", m.attemptFailures)
	}
}

func TestMemoryKeepsFailuresWhileForgejoSilent(t *testing.T) {
	m := newMemory()
	m.attemptFailed("handle-a", start)
	complete(m, forgejoSilent(off), 10*time.Second)
	got := failures(m, seen(off, decision.Waiting), 20*time.Second)
	if want := (decision.Failures{Count: 1, SinceLast: 20 * time.Second}); got != want {
		t.Errorf("obtenu %+v, attendu %+v", got, want)
	}
}

func TestMemoryNoFailure(t *testing.T) {
	t.Run("le job a commencé avant l'extinction", func(t *testing.T) {
		m := newMemory()
		m.launched("capsule-1", "handle-a", forgejo.Registration{})
		if got := failures(m, seen(off, decision.Running), time.Minute); got.Count != 0 {
			t.Errorf("obtenu %+v, aucun échec attendu", got)
		}
	})
	t.Run("capsule retrouvée après un redémarrage : repartir tout de suite (P6)", func(t *testing.T) {
		m := newMemory()
		complete(m, seen(onNamedA, decision.Waiting), 0)
		if got := failures(m, seen(off, decision.Waiting), time.Minute); got.Count != 0 {
			t.Errorf("obtenu %+v, aucun échec attendu", got)
		}
	})
}

func TestMemoryCapsuleFailures(t *testing.T) {
	m := newMemory()
	m.capsuleFailed("capsule-1", start)
	m.capsuleFailed("capsule-1", start.Add(10*time.Second))
	got := complete(m, seen(off, ""), 40*time.Second)
	if want := (decision.Failures{Count: 2, SinceLast: 30 * time.Second}); got.Failures != want {
		t.Errorf("obtenu %+v, attendu %+v (P1)", got.Failures, want)
	}

	m.launched("capsule-1", "handle-a", forgejo.Registration{})
	if got := complete(m, seen(on, decision.Waiting), 50*time.Second); got.Failures.Count != 0 {
		t.Errorf("lancement réussi : les échecs devraient être oubliés, obtenu %+v", got.Failures)
	}
}
