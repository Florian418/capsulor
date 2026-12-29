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
	callRollback = "remettre à neuf 134 propre"
	callStart    = "allumer 134"
	callCreate   = "créer capsulor-capsule-1-handle-a"
	callStop     = "éteindre 134"
	callToken    = `écrire 134 /run/capsulor/token "jeton-a"`
	callJobEnv   = `écrire 134 /run/capsulor/job.env "CAPSULOR_UUID=uuid-a\nCAPSULOR_HANDLE=handle-a\n"`
	callReady    = `écrire 134 /run/capsulor/pret "1"`
)

// scene est un hôtel d'une chambre, avec « handle-a » en attente au départ.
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

// pass fait un passage à cette heure, et vérifie les actions demandées dans l'ordre.
func (s *scene) pass(after time.Duration, want ...string) {
	s.Helper()
	s.journal.calls = nil
	s.cycle.now = func() time.Time { return start.Add(after) }
	s.cycle.RunOnce(context.Background())
	if !slices.Equal(s.journal.calls, want) {
		s.Errorf("après %v : obtenu %q, attendu %q", after, s.journal.calls, want)
	}
}

func TestRunOnceNormalJob(t *testing.T) {
	s := newScene(t)
	s.pass(0, callRollback, callStart, callCreate)

	s.power(true, 10*time.Second)
	s.forge.runners = []decision.Runner{ourRunner(7, "capsulor-capsule-1-handle-a")}
	s.pass(10*time.Second, callToken, callJobEnv, callReady)
	s.pass(20 * time.Second) // jeton déposé une seule fois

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
	s.pass(20 * time.Second) // le job est peut-être parti : ne rien redéposer
}

func TestRunOnceStopsInsteadOfDepositing(t *testing.T) {
	s := newScene(t)
	s.pass(0, callRollback, callStart, callCreate)
	s.power(true, 3*time.Minute)
	s.pass(3*time.Minute, callStop)
}

// Un lancement raté s'arrête à l'étape en échec, et la capsule attend avant l'essai suivant.
func TestRunOnceLaunchFails(t *testing.T) {
	tests := []struct {
		name    string
		failing string
		want    []string
	}{
		{name: "remise à neuf ratée : ne pas allumer (R1, P1)", failing: callRollback, want: []string{callRollback}},
		{name: "allumage raté : ne pas créer de runner", failing: callStart, want: []string{callRollback, callStart}},
		{name: "création du runner ratée", failing: callCreate, want: []string{callRollback, callStart, callCreate}},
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
	s.pass(10*time.Second, callStop) // l'arrêt a échoué : réessayer
}

func TestRunOnceAfterRestart(t *testing.T) {
	s := newScene(t)
	s.power(true, time.Minute)
	s.forge.runners = []decision.Runner{ourRunner(7, "capsulor-capsule-1-handle-a")}
	s.pass(0) // jeton perdu avec l'ancien processus : ne rien déposer
	s.pass(10*time.Second, callStop)

	s.power(false, 0)
	s.pass(20*time.Second, "supprimer 7", callRollback, callStart, callCreate)
}

func TestRunOnceCapsuleOffWhileForgejoSilent(t *testing.T) {
	s := newScene(t)
	s.pass(0, callRollback, callStart, callCreate)
	s.forge.attemptsErr = errors.New("Forgejo muet")
	s.pass(10 * time.Second) // VM éteinte : rien à y déposer
}
func TestRunOnceCleansBeforeLaunching(t *testing.T) {
	s := newScene(t, "supprimer 5")
	s.forge.runners = []decision.Runner{ourRunner(5, "capsulor-capsule-1-ancien"), ourRunner(6, "capsulor-capsule-1-autre")}
	s.pass(0, "supprimer 5", "supprimer 6", callRollback, callStart, callCreate)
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
	s.forge.runners = []decision.Runner{{ID: 9, Name: "intrus", Labels: []string{"docker"}}}
	s.hypervisor.states = nil
	s.pass(2*time.Hour + 10*time.Second)
	s.hypervisor.states = map[int]proxmox.State{134: {}}
	s.pass(2*time.Hour + 20*time.Second)

	for _, want := range []string{`"capsule":"capsule-1"`, `"handle":"handle-a"`, string(decision.TooLong), "VM muette", "intrus"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("%q manque dans les journaux :\n%s", want, output.String())
		}
	}
	if strings.Contains(output.String(), "jeton-a") {
		t.Errorf("le jeton apparaît dans les journaux :\n%s", output.String())
	}
}

// Un journal qui annonce un succès après un échec, ou l'inverse, égarerait le dépannage.
func TestRunOnceLogsTellTheTruth(t *testing.T) {
	stopping := func(s *scene) {
		s.power(true, time.Minute)
	}
	cleaning := func(s *scene) {
		s.forge.attempts = nil
		s.forge.runners = []decision.Runner{ourRunner(5, "capsulor-capsule-1-ancien")}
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
		{name: "arrêt", prepare: stopping, call: callStop, success: "capsule arrêtée", failure: "arrêt de la capsule raté"},
		{name: "ménage", prepare: cleaning, call: "supprimer 5", success: "runner oublié supprimé", failure: "suppression d'un runner oublié ratée"},
		{name: "dépôt", prepare: depositing, call: callReady, success: "job confié à la capsule", failure: "job peut-être déjà parti"},
	}

	for _, test := range tests {
		t.Run(test.name+" réussi", func(t *testing.T) {
			output := logsOf(newScene(t), test.prepare)
			if !strings.Contains(output, test.success) || strings.Contains(output, test.failure) {
				t.Errorf("le journal devrait annoncer un succès, et lui seul :\n%s", output)
			}
		})
		t.Run(test.name+" raté", func(t *testing.T) {
			output := logsOf(newScene(t, test.call), test.prepare)
			if !strings.Contains(output, test.failure) || !strings.Contains(output, "échec simulé") {
				t.Errorf("le journal devrait annoncer l'échec et sa cause :\n%s", output)
			}
		})
	}
}

// logsOf prépare la scène, fait un passage et rend ce qu'il a écrit au journal.
func logsOf(s *scene, prepare func(*scene)) string {
	prepare(s)
	var output bytes.Buffer
	s.cycle.logger = slog.New(slog.NewTextHandler(&output, nil))
	s.cycle.RunOnce(context.Background())
	return output.String()
}

func TestRunOnceLogsTheEnd(t *testing.T) {
	const finished = "job fini, capsule libre"
	const notStarted = "capsule éteinte avant le début du job"
	const stillRunning = "capsule éteinte, mais Forgejo voit encore le job en cours"

	tests := []struct {
		name   string
		status decision.AttemptStatus
		want   string
	}{
		{name: "job fini", status: "", want: finished},
		{name: "job toujours en attente", status: decision.Waiting, want: notStarted},
		{name: "job encore en cours pour Forgejo", status: decision.Running, want: stillRunning},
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
					t.Errorf("attendu seulement %q :\n%s", test.want, output)
				}
			}
			if !strings.Contains(output, "capsule=capsule-1 handle=handle-a") {
				t.Errorf("la capsule ou le handle manque :\n%s", output)
			}
			if again := logsOf(s, func(s *scene) { s.forge.attempts = nil }); strings.Contains(again, "capsule-1") {
				t.Errorf("la fin ne devrait être annoncée qu'une fois :\n%s", again)
			}
		})
	}
}
