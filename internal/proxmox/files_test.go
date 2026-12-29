package proxmox

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

const fileContent = "secret+of/runner=&é\n"

func TestWriteFile(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method %s, want POST", r.Method)
		}
		if want := "/api2/json/nodes/my-node/qemu/134/agent/file-write"; r.URL.Path != want {
			t.Errorf("path %s, want %s", r.URL.Path, want)
		}
		if r.URL.RawQuery != "" {
			t.Error("parameters in the address: the server's logs keep it (R8)")
		}
		if got := r.PostFormValue("file"); got != "/run/capsulor/token" {
			t.Errorf("file %q", got)
		}
		if got := r.PostFormValue("content"); got != fileContent {
			t.Errorf("content %q, want %q", got, fileContent)
		}
		io.WriteString(w, `{"data": null}`)
	})
	if err := client.WriteFile(context.Background(), 134, "/run/capsulor/token", fileContent); err != nil {
		t.Error(err)
	}
}

// refusingTransport answers with an error whose message repeats the content sent.
type refusingTransport struct{}

func (refusingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusInternalServerError,
		Status:     "500 cannot write:" + fileContent,
		Body:       io.NopCloser(strings.NewReader(`{"message": "` + fileContent + `"}`)),
		Request:    r,
	}, nil
}

func TestWriteFileErrorHidesContent(t *testing.T) {
	client := New("http://127.0.0.1", "my-node", testToken, refusingTransport{})
	err := client.WriteFile(context.Background(), 134, "/run/capsulor/token", fileContent)
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("the content appears in the error: %v", err)
	}
	if !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "/run/capsulor/token") {
		t.Errorf("the code or the file is missing from the error: %v", err)
	}
}

func TestOtherErrorsKeepReason(t *testing.T) {
	client := New("http://127.0.0.1", "my-node", testToken, refusingTransport{})
	err := client.Start(context.Background(), 134)
	if err == nil || !strings.Contains(err.Error(), "cannot write") {
		t.Errorf("the reason given by Proxmox is missing: %v", err)
	}
}
