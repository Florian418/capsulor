package proxmox

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

const fileContent = "jeton+du/runner=&é\n"

func TestWriteFile(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("méthode %s, attendu POST", r.Method)
		}
		if want := "/api2/json/nodes/mon-noeud/qemu/134/agent/file-write"; r.URL.Path != want {
			t.Errorf("chemin %s, attendu %s", r.URL.Path, want)
		}
		if r.URL.RawQuery != "" {
			t.Error("paramètres dans l'adresse : les journaux du serveur la gardent (R8)")
		}
		if got := r.PostFormValue("file"); got != "/run/capsulor/token" {
			t.Errorf("fichier %q", got)
		}
		if got := r.PostFormValue("content"); got != fileContent {
			t.Errorf("contenu %q, attendu %q", got, fileContent)
		}
		io.WriteString(w, `{"data": null}`)
	})
	if err := client.WriteFile(context.Background(), 134, "/run/capsulor/token", fileContent); err != nil {
		t.Error(err)
	}
}

// refusingTransport répond par une erreur dont le message répète le contenu envoyé.
type refusingTransport struct{}

func (refusingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusInternalServerError,
		Status:     "500 écriture impossible : " + fileContent,
		Body:       io.NopCloser(strings.NewReader(`{"message": "` + fileContent + `"}`)),
		Request:    r,
	}, nil
}

func TestWriteFileErrorHidesContent(t *testing.T) {
	client := New("http://127.0.0.1", "mon-noeud", testToken, refusingTransport{})
	err := client.WriteFile(context.Background(), 134, "/run/capsulor/token", fileContent)
	if err == nil {
		t.Fatal("aucune erreur")
	}
	if strings.Contains(err.Error(), "jeton") {
		t.Errorf("le contenu apparaît dans l'erreur : %v", err)
	}
	if !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "/run/capsulor/token") {
		t.Errorf("le code ou le fichier manque dans l'erreur : %v", err)
	}
}

func TestOtherErrorsKeepReason(t *testing.T) {
	client := New("http://127.0.0.1", "mon-noeud", testToken, refusingTransport{})
	err := client.Start(context.Background(), 134)
	if err == nil || !strings.Contains(err.Error(), "écriture impossible") {
		t.Errorf("la raison donnée par Proxmox manque : %v", err)
	}
}
