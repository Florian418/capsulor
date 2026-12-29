package cycle

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Florian418/capsulor/internal/decision"
	"github.com/Florian418/capsulor/internal/proxmox"
)

const (
	callRollback = "roll back 134 clean"
	callStart    = "start 134"
	callCreate   = "create capsulor-capsule-1-handle-a"
	callStop     = "stop 134"
	callToken    = `write 134 /run/capsulor/token "secret-a"`
	callJobEnv   = `write 134 /run/capsulor/job.env "CAPSULOR_UUID=uuid-a\nCAPSULOR_HANDLE=handle-a\n"`
	callReady    = `write 134 /run/capsulor/ready "1"`
)

// scene is a hotel with a single room, with "handle-a" waiting at the start.
type scene struct {
	*testing.T
	cycle      *Cycle
	forge      *fakeForge
	hypervisor *fakeHypervisor
	journal    *journal
}

func newScene(t *testing.T, failing ...string) *scene {
	log := &journal{fail: map[string]bool{}}
	for _, call := range failing {
		log.fail[call] = true
	}
	forge := &fakeForge{journal: log}
	hypervisor := &fakeHypervisor{journal: log, states: map[int]proxmox.State{134: {}}}
	s := &scene{T: t, forge: forge, hypervisor: hypervisor, journal: log}
	s.cycle = newTestCycle(forge, hypervisor, []Capsule{capsule1})
	s.job(decision.Waiting)
	return s
}

func (s *scene) job(status decision.AttemptStatus) {
	s.forge.attempts = []decision.Attempt{{ID: 1, Handle: "handle-a", Status: status, Labels: []string{"docker"}}}
}

func (s *scene) power(on bool, uptime time.Duration) {
	s.hypervisor.states[134] = proxmox.State{PoweredOn: on, Uptime: uptime}
}

// pass runs one cycle at this time, and checks the actions requested, in order.
func (s *scene) pass(after time.Duration, want ...string) {
	s.Helper()
	s.journal.calls = nil
	s.cycle.now = func() time.Time { return start.Add(after) }
	s.cycle.RunOnce(context.Background())
	if !slices.Equal(s.journal.calls, want) {
		s.Errorf("after %v: got %q, want %q", after, s.journal.calls, want)
	}
}

func TestRunOnceNormalJob(t *testing.T) {
	s := newScene(t)
	s.pass(0, callRollback, callStart, callCreate)

	s.power(true, 10*time.Second)
	s.forge.runners = []decision.Runner{ourRunner(7, "capsulor-capsule-1-handle-a")}
	s.pass(10*time.Second, callToken, callJobEnv, callReady)
	s.pass(20 * time.Second) // token deposited only once

	s.job(decision.Running)
	s.pass(30 * time.Second)

	s.forge.attempts, s.forge.runners = nil, nil
	s.power(false, 0)
	s.pass(40 * time.Second)
}

func TestRunOnceRetriesDeposit(t *testing.T) {
	for _, failing := range []string{callToken, callJobEnv} {
		s := newScene(t, failing)
		s.pass(0, callRollback, callStart, callCreate)

		s.power(true, 10*time.Second)
		if failing == callToken {
			s.pass(10*time.Second, callToken)
		} else {
			s.pass(10*time.Second, callToken, callJobEnv)
		}
		s.journal.fail = nil
		s.pass(20*time.Second, callToken, callJobEnv, callReady)
	}
}

func TestRunOnceReadyErrorMayMeanStarted(t *testing.T) {
	s := newScene(t, callReady)
	s.pass(0, callRollback, callStart, callCreate)
	s.power(true, 10*time.Second)
	s.pass(10*time.Second, callToken, callJobEnv, callReady)
	s.pass(20 * time.Second) // the job may have started: deposit nothing again
}

func TestRunOnceStopsInsteadOfDepositing(t *testing.T) {
	s := newScene(t)
	s.pass(0, callRollback, callStart, callCreate)
	s.power(true, 3*time.Minute)
	s.pass(3*time.Minute, callStop)
}

// A failed launch stops at the failing step, and the capsule waits before the next try.
func TestRunOnceLaunchFails(t *testing.T) {
	tests := []struct {
		name    string
		failing string
		want    []string
	}{
		{name: "failed reset: do not power on (R1, P1)", failing: callRollback, want: []string{callRollback}},
		{name: "failed power-on: do not create a runner", failing: callStart, want: []string{callRollback, callStart}},
		{name: "failed runner creation", failing: callCreate, want: []string{callRollback, callStart, callCreate}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s := newScene(t, test.failing)
			s.pass(0, test.want...)
			s.pass(59 * time.Second)
			s.pass(60*time.Second, test.want...)
		})
	}
}

func TestRunOnceStopsForgottenCapsule(t *testing.T) {
	s := newScene(t, callStop)
	s.power(true, time.Minute)
	s.pass(0, callStop)
	s.pass(10*time.Second, callStop) // the stop failed: try again
}

func TestRunOnceAfterRestart(t *testing.T) {
	s := newScene(t)
	s.power(true, time.Minute)
	s.forge.runners = []decision.Runner{ourRunner(7, "capsulor-capsule-1-handle-a")}
	s.pass(0) // token lost with the old process: deposit nothing
	s.pass(10*time.Second, callStop)

	s.power(false, 0)
	s.pass(20*time.Second, "delete 7", callRollback, callStart, callCreate)
}

func TestRunOnceCapsuleOffWhileForgejoSilent(t *testing.T) {
	s := newScene(t)
	s.pass(0, callRollback, callStart, callCreate)
	s.forge.attemptsErr = errors.New("Forgejo silent")
	s.pass(10 * time.Second) // VM off: nothing to deposit
}
func TestRunOnceCleansBeforeLaunching(t *testing.T) {
	s := newScene(t, "delete 5")
	s.forge.runners = []decision.Runner{ourRunner(5, "capsulor-capsule-1-old"), ourRunner(6, "capsulor-capsule-1-other")}
	s.pass(0, "delete 5", "delete 6", callRollback, callStart, callCreate)
}

func TestRunOnceLogs(t *testing.T) {
	var output bytes.Buffer
	s := newScene(t)
	s.cycle.logger = slog.New(slog.NewJSONHandler(&output, nil))

	s.pass(0, callRollback, callStart, callCreate)
	s.power(true, 10*time.Second)
	s.pass(10*time.Second, callToken, callJobEnv, callReady)
	s.power(true, 2*time.Hour)
	s.pass(2*time.Hour, callStop)
	s.forge.runners = []decision.Runner{{ID: 9, Name: "intruder", Labels: []string{"docker"}}}
	s.hypervisor.states = nil
	s.pass(2*time.Hour + 10*time.Second)
	s.hypervisor.states = map[int]proxmox.State{134: {}}
	s.pass(2*time.Hour + 20*time.Second)

	for _, want := range []string{`"capsule":"capsule-1"`, `"handle":"handle-a"`, string(decision.TooLong), "VM silent", "intruder"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("%q missing from the logs:\n%s", want, output.String())
		}
	}
	if strings.Contains(output.String(), "secret-a") {
		t.Errorf("the token appears in the logs:\n%s", output.String())
	}
}

// A log announcing a success after a failure, or the opposite, would mislead troubleshooting.
func TestRunOnceLogsTellTheTruth(t *testing.T) {
	stopping := func(s *scene) {
		s.power(true, time.Minute)
	}
	cleaning := func(s *scene) {
		s.forge.attempts = nil
		s.forge.runners = []decision.Runner{ourRunner(5, "capsulor-capsule-1-old")}
	}
	depositing := func(s *scene) {
		s.cycle.RunOnce(context.Background())
		s.power(true, 10*time.Second)
	}

	tests := []struct {
		name    string
		prepare func(*scene)
		call    string
		success string
		failure string
	}{
		{name: "stop", prepare: stopping, call: callStop, success: "capsule stopped", failure: "failed to stop the capsule"},
		{name: "cleanup", prepare: cleaning, call: "delete 5", success: "orphan runner deleted", failure: "failed to delete an orphan runner"},
		{name: "deposit", prepare: depositing, call: callReady, success: "job handed to the capsule", failure: "the job may have already started"},
	}

	for _, test := range tests {
		t.Run(test.name+" succeeds", func(t *testing.T) {
			output := logsOf(newScene(t), test.prepare)
			if !strings.Contains(output, test.success) || strings.Contains(output, test.failure) {
				t.Errorf("the log should announce a success, and only that:\n%s", output)
			}
		})
		t.Run(test.name+" fails", func(t *testing.T) {
			output := logsOf(newScene(t, test.call), test.prepare)
			if !strings.Contains(output, test.failure) || !strings.Contains(output, "simulated failure") {
				t.Errorf("the log should announce the failure and its cause:\n%s", output)
			}
		})
	}
}

// logsOf prepares the scene, runs one cycle and returns what it logged.
func logsOf(s *scene, prepare func(*scene)) string {
	prepare(s)
	var output bytes.Buffer
	s.cycle.logger = slog.New(slog.NewTextHandler(&output, nil))
	s.cycle.RunOnce(context.Background())
	return output.String()
}

func TestRunOnceLogsTheEnd(t *testing.T) {
	const finished = "job finished, capsule free"
	const notStarted = "capsule off before the job started"
	const stillRunning = "capsule off, but Forgejo still sees the job running"

	tests := []struct {
		name   string
		status decision.AttemptStatus
		want   string
	}{
		{name: "job finished", status: "", want: finished},
		{name: "job still waiting", status: decision.Waiting, want: notStarted},
		{name: "job still running for Forgejo", status: decision.Running, want: stillRunning},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s := newScene(t)
			s.cycle.RunOnce(context.Background())
			if test.status == "" {
				s.forge.attempts = nil
			} else {
				s.job(test.status)
			}
			output := logsOf(s, func(*scene) {})
			for _, message := range []string{finished, notStarted, stillRunning} {
				if strings.Contains(output, message) != (message == test.want) {
					t.Errorf("want only %q:\n%s", test.want, output)
				}
			}
			if !strings.Contains(output, "capsule=capsule-1 handle=handle-a") {
				t.Errorf("the capsule or the handle is missing:\n%s", output)
			}
			if again := logsOf(s, func(s *scene) { s.forge.attempts = nil }); strings.Contains(again, "capsule-1") {
				t.Errorf("the end should be announced only once:\n%s", again)
			}
		})
	}
}
