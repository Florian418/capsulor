package forgejo

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"testing"

	"github.com/Florian418/capsulor/internal/decision"
)

func TestRunnersRequest(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if want := "/api/v1/orgs/my-organization/actions/runners"; r.URL.Path != want {
			t.Errorf("path %s, want %s", r.URL.Path, want)
		}
		if got := r.URL.Query().Get("visible"); got != "true" {
			t.Errorf("visible=%q: the runners of the whole instance would be missed (R10)", got)
		}
		w.Header().Set("X-Total-Count", "0")
		io.WriteString(w, "[]")
	})
	got, err := client.Runners(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("got %+v, want no runner", got)
	}
}

func TestRunners(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Total-Count", "3")
		io.WriteString(w, `[
			{"id": 7, "uuid": "u7", "name": "capsulor-capsule-1-handle-a", "labels": ["docker", "arm"], "ephemeral": true, "owner_id": 4, "repo_id": 0, "status": "idle"},
			{"id": 8, "uuid": "u8", "name": "instance", "labels": ["windows"], "ephemeral": false, "owner_id": 0, "repo_id": 0, "status": "offline"},
			{"id": 9, "uuid": "u9", "name": "repository", "labels": [], "ephemeral": false, "owner_id": 0, "repo_id": 5, "status": "active"}
		]`)
	})
	want := []decision.Runner{
		{ID: 7, Name: "capsulor-capsule-1-handle-a", Labels: []string{"docker", "arm"}, Ephemeral: true, InOrganization: true},
		{ID: 8, Name: "instance", Labels: []string{"windows"}},
		{ID: 9, Name: "repository", Labels: []string{}},
	}

	got, err := client.Runners(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestRunnersReadsEveryPage(t *testing.T) {
	pages := map[string]string{
		"1": `[{"id": 1, "name": "a"}, {"id": 2, "name": "b"}]`,
		"2": `[{"id": 3, "name": "c"}]`,
	}
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		body, exists := pages[page]
		if !exists {
			t.Errorf("page %q requested for nothing", page)
			body = "[]"
		}
		w.Header().Set("X-Total-Count", "3")
		io.WriteString(w, body)
	})

	runners, err := client.Runners(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, runner := range runners {
		got = append(got, runner.ID)
	}
	if want := []int64{1, 2, 3}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// An incomplete list could hide a foreign runner (R10): it must be an error.
func TestRunnersErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		total  string
		body   string
	}{
		{name: "access denied", status: http.StatusForbidden, total: "0", body: `[]`},
		{name: "missing total", status: http.StatusOK, body: `[]`},
		{name: "unreadable total", status: http.StatusOK, total: "many", body: `[]`},
		{name: "fewer runners than the announced total", status: http.StatusOK, total: "2", body: `[]`},
		{name: "runner without an id", status: http.StatusOK, total: "1", body: `[{"name": "a"}]`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if test.total != "" {
					w.Header().Set("X-Total-Count", test.total)
				}
				w.WriteHeader(test.status)
				io.WriteString(w, test.body)
			})
			if got, err := client.Runners(context.Background()); err == nil {
				t.Errorf("no error, got %+v", got)
			}
		})
	}
}
