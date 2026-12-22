package cycle

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"capsulor/internal/decision"
	"capsulor/internal/forgejo"
	"capsulor/internal/proxmox"
)

// world simule Forgejo, Proxmox et une VM qui exécute vraiment les jobs confiés. Il survit aux
// plantages de Capsulor, comme en vrai.
type world struct {
	t       *testing.T
	clock   time.Time
	jobs    []decision.Attempt // en attente ou en cours
	runners []decision.Runner
	lastID  int64
	runs    map[string]int // nombre d'exécutions par handle

	on        bool
	onSince   time.Time
	dirty     bool // un job est passé depuis la dernière remise à neuf
	files     map[string]string
	runningID string // handle du job en cours dans la VM
	remaining int    // passages restants avant la fin de ce job
	jobPasses int    // durée d'un job, en passages

	calls      int
	crashAt    int  // numéro de l'appel qui fait planter Capsulor ; zéro pour jamais
	afterwards bool // planter juste après l'effet de l'appel, et non juste avant
}

type crash struct{}

// call compte un appel de Capsulor, applique son effet, et fait planter Capsulor au moment choisi.
func (w *world) call(effect func() error) error {
	w.calls++
	if w.calls == w.crashAt && !w.afterwards {
		panic(crash{})
	}
	err := effect()
	if w.calls == w.crashAt {
		panic(crash{})
	}
	return err
}

func (w *world) Attempts(context.Context) (jobs []decision.Attempt, err error) {
	err = w.call(func() error { jobs = slices.Clone(w.jobs); return nil })
	return jobs, err
}

func (w *world) Runners(context.Context) (runners []decision.Runner, err error) {
	err = w.call(func() error { runners = slices.Clone(w.runners); return nil })
	return runners, err
}

func (w *world) CreateRunner(_ context.Context, name string) (created forgejo.Registration, err error) {
	err = w.call(func() error {
		w.lastID++
		w.runners = append(w.runners, ourRunner(w.lastID, name))
		created = forgejo.Registration{ID: w.lastID, UUID: "uuid", Token: forgejo.Secret(fmt.Sprintf("jeton-%d", w.lastID))}
		return nil
	})
	return created, err
}

func (w *world) DeleteRunner(_ context.Context, id int64) error {
	return w.call(func() error { w.removeRunner(id); return nil })
}

func (w *world) CheckPermissions(context.Context, int) error { return nil }

func (w *world) State(context.Context, int) (state proxmox.State, err error) {
	err = w.call(func() error {
		if w.on {
			state = proxmox.State{PoweredOn: true, Uptime: w.clock.Sub(w.onSince)}
		}
		return nil
	})
	return state, err
}

func (w *world) Rollback(context.Context, int, string) error {
	return w.call(func() error { w.powerOff(); w.dirty = false; return nil })
}

func (w *world) Start(context.Context, int) error {
	return w.call(func() error { w.on, w.onSince = true, w.clock; return nil })
}

func (w *world) Stop(context.Context, int) error {
	return w.call(func() error { w.powerOff(); return nil })
}

func (w *world) WriteFile(_ context.Context, _ int, path, content string) error {
	return w.call(func() error {
		if !w.on || w.clock.Sub(w.onSince) < 15*time.Second {
			return errors.New("l'agent ne répond pas")
		}
		w.files[path] = content
		return nil
	})
}

func (w *world) powerOff() {
	w.on, w.runningID = false, ""
	w.files = map[string]string{}
}

func (w *world) removeRunner(id int64) {
	w.runners = slices.DeleteFunc(w.runners, func(runner decision.Runner) bool { return runner.ID == id })
}

// runnerID donne le runner dont la VM a reçu le jeton, zéro s'il n'est plus inscrit.
func (w *world) runnerID() int64 {
	for _, runner := range w.runners {
		if w.files[tokenFile] == fmt.Sprintf("jeton-%d", runner.ID) {
			return runner.ID
		}
	}
	return 0
}

// tick avance de 10 secondes : la VM commence le job confié, ou le finit et s'éteint.
func (w *world) tick() {
	w.clock = w.clock.Add(10 * time.Second)
	if !w.on || w.files[readyFile] == "" {
		return
	}
	if w.runningID != "" {
		w.remaining--
		if w.remaining > 0 {
			return
		}
		w.jobs = slices.DeleteFunc(w.jobs, func(job decision.Attempt) bool { return job.Handle == w.runningID })
		w.removeRunner(w.runnerID())
		w.powerOff()
		return
	}
	i := slices.IndexFunc(w.jobs, func(job decision.Attempt) bool {
		return job.Status == decision.Waiting && strings.Contains(w.files[jobFile], "CAPSULOR_HANDLE="+job.Handle+"\n")
	})
	if i < 0 || w.runnerID() == 0 {
		w.powerOff()
		return
	}
	if w.dirty {
		w.t.Errorf("%s démarre sur une VM qui n'a pas été remise à neuf (R1)", w.jobs[i].Handle)
	}
	w.dirty = true
	w.runningID = w.jobs[i].Handle
	w.remaining = w.jobPasses
	w.jobs[i].Status = decision.Running
	w.runs[w.runningID]++
}

// live fait tourner Capsulor pendant 20 minutes simulées ; après un plantage, un nouveau processus repart
// sans mémoire.
func (w *world) live() {
	start := func() *Cycle {
		cycle := newTestCycle(w, w, []Capsule{capsule1})
		cycle.now = func() time.Time { return w.clock }
		return cycle
	}
	cycle := start()
	for range 120 {
		func() {
			defer func() {
				if cause := recover(); cause != nil {
					if cause != (crash{}) {
						panic(cause)
					}
					cycle = start()
				}
			}()
			cycle.RunOnce(context.Background())
		}()
		w.tick()
	}
}

func newWorld(t *testing.T) *world {
	return &world{
		t:         t,
		jobPasses: 1,
		clock:     start,
		runs:      map[string]int{},
		files:     map[string]string{},
		jobs: []decision.Attempt{
			{ID: 2, Handle: "second", Status: decision.Waiting, Labels: []string{"docker"}},
			{ID: 1, Handle: "premier", Status: decision.Waiting, Labels: []string{"docker"}},
		},
	}
}

func (w *world) check() {
	w.t.Helper()
	if len(w.jobs) != 0 || w.runs["premier"] != 1 || w.runs["second"] != 1 {
		w.t.Errorf("chaque job devrait avoir tourné une fois : exécutions %v, restants %v", w.runs, w.jobs)
	}
	if w.on {
		w.t.Error("la VM est restée allumée sans job")
	}
	if len(w.runners) != 0 {
		w.t.Errorf("runners oubliés : %v", w.runners)
	}
}

// Capsulor est arrêté brutalement avant ou après chacun de ses appels, l'un après l'autre.
func TestSurvivesCrashAnywhere(t *testing.T) {
	reference := newWorld(t)
	reference.live()
	reference.check()

	// Les derniers appels ne font que lire l'état d'une capsule au repos : 200 couvrent les deux jobs.
	last := min(reference.calls, 200)
	for crashAt := 1; crashAt <= last; crashAt++ {
		for _, afterwards := range []bool{false, true} {
			t.Run(fmt.Sprintf("appel %d, après=%t", crashAt, afterwards), func(t *testing.T) {
				w := newWorld(t)
				w.crashAt, w.afterwards = crashAt, afterwards
				w.live()
				w.check()
			})
		}
	}
}
