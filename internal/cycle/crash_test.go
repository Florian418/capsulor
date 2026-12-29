package cycle

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Florian418/capsulor/internal/decision"
	"github.com/Florian418/capsulor/internal/forgejo"
	"github.com/Florian418/capsulor/internal/proxmox"
)

// world simule Forgejo, Proxmox et des VM qui exécutent vraiment les jobs confiés. Il survit aux
// plantages de Capsulor, comme en vrai.
type world struct {
	t       *testing.T
	clock   time.Time
	jobs    []decision.Attempt // en attente ou en cours
	runners []decision.Runner
	lastID  int64
	runs    map[string]int // nombre d'exécutions par handle

	capsules  []Capsule // celles de la configuration de Capsulor
	vms       map[int]*machine
	jobPasses int // durée d'un job, en passages
	peak      int // plus grand nombre de jobs en cours en même temps

	faults     faults
	faultsFrom int            // les pannes commencent quand il reste au plus ce nombre de jobs
	canceled   map[string]int // nombre d'annulations par handle

	calls      int
	crashAt    int  // numéro de l'appel qui fait planter Capsulor ; zéro pour jamais
	afterwards bool // planter juste après l'effet de l'appel, et non juste avant
}

// machine est une VM simulée.
type machine struct {
	on        bool
	onSince   time.Time
	dirty     bool // un job est passé depuis la dernière remise à neuf
	used      bool // la VM a été allumée depuis la dernière remise à neuf
	files     map[string]string
	runningID string // handle du job en cours dans la VM
	remaining int    // passages restants avant la fin de ce job
	hung      bool   // le job est fini, mais la VM ne s'éteint pas
	silent    bool   // l'agent ne répond pas de tout cet allumage
}

type crash struct{}

// faults compte les pannes encore à provoquer, une par occasion.
type faults struct {
	rollback int // la remise à neuf échoue
	start    int // l'allumage échoue
	agent    int // la VM s'allume, mais son agent ne répond pas
	held     int // le job est retenu : le runner attend sans fin
	canceled int // le job est annulé pendant que le runner l'attend
	endless  int // le job ne finit jamais
	hung     int // la VM reste allumée après le job
}

// fails dit si la panne doit se produire maintenant, et la décompte.
func (w *world) fails(remaining *int) bool {
	if *remaining == 0 || len(w.jobs) > w.faultsFrom {
		return false
	}
	*remaining--
	return true
}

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

func (w *world) State(_ context.Context, vmid int) (state proxmox.State, err error) {
	vm := w.vms[vmid]
	err = w.call(func() error {
		if vm.on {
			state = proxmox.State{PoweredOn: true, Uptime: w.clock.Sub(vm.onSince)}
		}
		return nil
	})
	return state, err
}

func (w *world) Rollback(_ context.Context, vmid int, _ string) error {
	vm := w.vms[vmid]
	return w.call(func() error {
		if w.fails(&w.faults.rollback) {
			return errors.New("remise à neuf impossible")
		}
		vm.powerOff()
		vm.dirty, vm.used = false, false
		return nil
	})
}

func (w *world) Start(_ context.Context, vmid int) error {
	vm := w.vms[vmid]
	return w.call(func() error {
		if vm.used {
			w.t.Error("la VM est rallumée sans remise à neuf (R1)")
		}
		if w.fails(&w.faults.start) {
			return errors.New("allumage impossible")
		}
		vm.on, vm.onSince, vm.used = true, w.clock, true
		vm.silent = w.fails(&w.faults.agent)
		return nil
	})
}

func (w *world) Stop(_ context.Context, vmid int) error {
	vm := w.vms[vmid]
	return w.call(func() error {
		// Forgejo marque en échec le job d'une VM coupée.
		w.jobs = slices.DeleteFunc(w.jobs, func(job decision.Attempt) bool { return job.Handle == vm.runningID })
		vm.powerOff()
		return nil
	})
}

func (w *world) WriteFile(_ context.Context, vmid int, path, content string) error {
	vm := w.vms[vmid]
	return w.call(func() error {
		if !vm.on || vm.silent || w.clock.Sub(vm.onSince) < 15*time.Second {
			return errors.New("l'agent ne répond pas")
		}
		vm.files[path] = content
		return nil
	})
}

func (vm *machine) powerOff() {
	vm.on, vm.runningID, vm.hung, vm.silent = false, "", false, false
	vm.files = map[string]string{}
}

func (w *world) removeRunner(id int64) {
	w.runners = slices.DeleteFunc(w.runners, func(runner decision.Runner) bool { return runner.ID == id })
}

// runnerID donne le runner dont la VM a reçu le jeton, zéro s'il n'est plus inscrit.
func (w *world) runnerID(vm *machine) int64 {
	for _, runner := range w.runners {
		if vm.files[tokenFile] == fmt.Sprintf("jeton-%d", runner.ID) {
			return runner.ID
		}
	}
	return 0
}

// tick avance de 10 secondes toutes les VM.
func (w *world) tick() {
	w.clock = w.clock.Add(10 * time.Second)
	running := 0
	for _, capsule := range w.capsules {
		vm := w.vms[capsule.VMID]
		w.advance(vm)
		if vm.runningID != "" {
			running++
		}
	}
	w.peak = max(w.peak, running)
}

// advance fait commencer à la VM le job confié, ou le finit et l'éteint.
func (w *world) advance(vm *machine) {
	if !vm.on || vm.hung || vm.files[readyFile] == "" {
		return
	}
	if vm.runningID != "" {
		vm.remaining--
		if vm.remaining > 0 {
			return
		}
		hung := w.fails(&w.faults.hung)
		w.jobs = slices.DeleteFunc(w.jobs, func(job decision.Attempt) bool { return job.Handle == vm.runningID })
		w.removeRunner(w.runnerID(vm))
		if hung {
			vm.runningID, vm.hung = "", true
			return
		}
		vm.powerOff()
		return
	}
	i := slices.IndexFunc(w.jobs, func(job decision.Attempt) bool {
		return job.Status == decision.Waiting && strings.Contains(vm.files[jobFile], "CAPSULOR_HANDLE="+job.Handle+"\n")
	})
	if i < 0 || w.runnerID(vm) == 0 {
		vm.powerOff()
		return
	}
	if w.fails(&w.faults.held) {
		vm.hung = true
		return
	}
	if w.fails(&w.faults.canceled) {
		w.canceled[w.jobs[i].Handle]++
		w.jobs = slices.Delete(w.jobs, i, i+1)
		vm.hung = true
		return
	}
	if vm.dirty {
		w.t.Errorf("%s démarre sur une VM qui n'a pas été remise à neuf (R1)", w.jobs[i].Handle)
	}
	vm.dirty = true
	vm.runningID = w.jobs[i].Handle
	vm.remaining = w.jobPasses
	if w.fails(&w.faults.endless) {
		vm.remaining = math.MaxInt
	}
	w.jobs[i].Status = decision.Running
	w.runs[vm.runningID]++
}

// live fait tourner Capsulor pendant ce nombre de passages de 10 secondes ; après un plantage, un nouveau
// processus repart sans mémoire.
func (w *world) live(passes int) {
	start := func() *Cycle {
		cycle := newTestCycle(w, w, w.capsules)
		cycle.now = func() time.Time { return w.clock }
		return cycle
	}
	cycle := start()
	for range passes {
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

func newWorld(t *testing.T, capsules ...Capsule) *world {
	vms := map[int]*machine{}
	for _, capsule := range capsules {
		vms[capsule.VMID] = &machine{files: map[string]string{}}
	}
	return &world{
		capsules:   capsules,
		vms:        vms,
		t:          t,
		jobPasses:  1,
		clock:      start,
		runs:       map[string]int{},
		canceled:   map[string]int{},
		faultsFrom: 2,
		jobs: []decision.Attempt{
			{ID: 2, Handle: "second", Status: decision.Waiting, Labels: []string{"docker"}},
			{ID: 1, Handle: "premier", Status: decision.Waiting, Labels: []string{"docker"}},
		},
	}
}

func (w *world) check() {
	w.t.Helper()
	first, second := w.runs["premier"]+w.canceled["premier"], w.runs["second"]+w.canceled["second"]
	if len(w.jobs) != 0 || first != 1 || second != 1 {
		w.t.Errorf("chaque job devrait avoir tourné une fois : exécutions %v, annulations %v, restants %v", w.runs, w.canceled, w.jobs)
	}
	for vmid, vm := range w.vms {
		if vm.on {
			w.t.Errorf("la VM %d est restée allumée sans job", vmid)
		}
	}
	if len(w.runners) != 0 {
		w.t.Errorf("runners oubliés : %v", w.runners)
	}
}

// Capsulor est arrêté brutalement avant ou après chacun de ses appels, l'un après l'autre.
func TestSurvivesCrashAnywhere(t *testing.T) {
	reference := newWorld(t, capsule1)
	reference.live(120)
	reference.check()

	// Les derniers appels ne font que lire l'état d'une capsule au repos : 200 couvrent les deux jobs.
	last := min(reference.calls, 200)
	for crashAt := 1; crashAt <= last; crashAt++ {
		for _, afterwards := range []bool{false, true} {
			t.Run(fmt.Sprintf("appel %d, après=%t", crashAt, afterwards), func(t *testing.T) {
				w := newWorld(t, capsule1)
				w.crashAt, w.afterwards = crashAt, afterwards
				w.live(120)
				w.check()
			})
		}
	}
}
