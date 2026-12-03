package binding

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/plugin"
	"github.com/nina-ai-dev/nina-live/setup"
)

// Her setup's Home Assistant step: the token checked against its API, kept in the plugin's settings folder.
func TestTheTokenStep(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/" || r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"message": "API running."}`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	ins := (ha{}).IntegrationsFor(plugin.Env{Config: map[string]any{"url": srv.URL}, ConfigDir: dir})
	if len(ins) != 1 || ins[0].ID != "home_assistant" || ins[0].Steps[0].URL != srv.URL+"/profile/security" {
		t.Fatalf("%+v", ins)
	}
	st := ins[0].Steps[0]
	s := setup.New(setup.Paths{})
	if r := st.Check(context.Background(), s, "bad"); r.OK || !strings.Contains(r.Detail, "refused") {
		t.Fatalf("a bad token: %+v", r)
	}
	if r := st.Check(context.Background(), s, "good"); !r.OK {
		t.Fatalf("a good token: %+v", r)
	}
	if err := st.Save(s, "good"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "token")); strings.TrimSpace(string(b)) != "good" {
		t.Fatalf("kept: %q", b)
	}
	if r := st.Check(context.Background(), s, ""); !r.OK {
		t.Fatalf("the kept token: %+v", r)
	}
}
