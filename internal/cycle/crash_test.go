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

// world simulates Forgejo, Proxmox and VMs that really run the jobs handed to them. It survives
// Capsulor's crashes, as in real life.
type world struct {
	t       *testing.T
	clock   time.Time
	jobs    []decision.Attempt // waiting or running
	runners []decision.Runner
	lastID  int64
	runs    map[string]int // number of executions by handle

	capsules  []Capsule // those of Capsulor's configuration
	vms       map[int]*machine
	jobPasses int // duration of a job, in cycles
	peak      int // highest number of jobs running at the same time

	faults     faults
	faultsFrom int            // faults start when at most this number of jobs is left
	canceled   map[string]int // number of cancellations by handle

	calls      int
	crashAt    int  // number of the call that crashes Capsulor; zero for never
	afterwards bool // crash just after the effect of the call, not just before
}

// machine is a simulated VM.
type machine struct {
	on        bool
	onSince   time.Time
	dirty     bool // a job has run since the last reset
	used      bool // the VM has been powered on since the last reset
	files     map[string]string
	runningID string // handle of the job running in the VM
	remaining int    // cycles left before the end of this job
	hung      bool   // the job is finished, but the VM does not power off
	silent    bool   // the agent does not answer during this whole boot
}

type crash struct{}

// faults counts the faults still to cause, one per opportunity.
type faults struct {
	rollback int // the reset fails
	start    int // the power-on fails
	agent    int // the VM powers on, but its agent does not answer
	held     int // the job is held back: the runner waits forever
	canceled int // the job is cancelled while the runner waits for it
	endless  int // the job never ends
	hung     int // the VM stays on after the job
}

// fails tells whether the fault must happen now, and counts it down.
func (w *world) fails(remaining *int) bool {
	if *remaining == 0 || len(w.jobs) > w.faultsFrom {
		return false
	}
	*remaining--
	return true
}

// call counts a call from Capsulor, applies its effect, and crashes Capsulor at the chosen moment.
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
		created = forgejo.Registration{ID: w.lastID, UUID: "uuid", Token: forgejo.Secret(fmt.Sprintf("secret-%d", w.lastID))}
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
			return errors.New("cannot reset")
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
			w.t.Error("the VM is powered on again without a reset (R1)")
		}
		if w.fails(&w.faults.start) {
			return errors.New("cannot power on")
		}
		vm.on, vm.onSince, vm.used = true, w.clock, true
		vm.silent = w.fails(&w.faults.agent)
		return nil
	})
}

func (w *world) Stop(_ context.Context, vmid int) error {
	vm := w.vms[vmid]
	return w.call(func() error {
		// Forgejo marks the job of a VM that was cut off as failed.
		w.jobs = slices.DeleteFunc(w.jobs, func(job decision.Attempt) bool { return job.Handle == vm.runningID })
		vm.powerOff()
		return nil
	})
}

func (w *world) WriteFile(_ context.Context, vmid int, path, content string) error {
	vm := w.vms[vmid]
	return w.call(func() error {
		if !vm.on || vm.silent || w.clock.Sub(vm.onSince) < 15*time.Second {
			return errors.New("the agent does not answer")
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

// runnerID returns the runner whose token the VM received, zero if it is no longer registered.
func (w *world) runnerID(vm *machine) int64 {
	for _, runner := range w.runners {
		if vm.files[tokenFile] == fmt.Sprintf("secret-%d", runner.ID) {
			return runner.ID
		}
	}
	return 0
}

// tick moves all the VMs forward by 10 seconds.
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

// advance makes the VM start the job handed to it, or finishes the job and powers the VM off.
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
		w.t.Errorf("%s starts on a VM that was not reset (R1)", w.jobs[i].Handle)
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

// live runs Capsulor for this number of 10-second cycles; after a crash, a new process starts again
// without any memory.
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
			{ID: 1, Handle: "first", Status: decision.Waiting, Labels: []string{"docker"}},
		},
	}
}

func (w *world) check() {
	w.t.Helper()
	first, second := w.runs["first"]+w.canceled["first"], w.runs["second"]+w.canceled["second"]
	if len(w.jobs) != 0 || first != 1 || second != 1 {
		w.t.Errorf("each job should have run once: executions %v, cancellations %v, remaining %v", w.runs, w.canceled, w.jobs)
	}
	for vmid, vm := range w.vms {
		if vm.on {
			w.t.Errorf("VM %d stayed on without a job", vmid)
		}
	}
	if len(w.runners) != 0 {
		w.t.Errorf("orphan runners: %v", w.runners)
	}
}

// Capsulor is killed before or after each of its calls, one after another.
func TestSurvivesCrashAnywhere(t *testing.T) {
	reference := newWorld(t, capsule1)
	reference.live(120)
	reference.check()

	// The last calls only read the state of an idle capsule: 200 cover both jobs.
	last := min(reference.calls, 200)
	for crashAt := 1; crashAt <= last; crashAt++ {
		for _, afterwards := range []bool{false, true} {
			t.Run(fmt.Sprintf("call %d, after=%t", crashAt, afterwards), func(t *testing.T) {
				w := newWorld(t, capsule1)
				w.crashAt, w.afterwards = crashAt, afterwards
				w.live(120)
				w.check()
			})
		}
	}
}
