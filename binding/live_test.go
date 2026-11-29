package binding

import (
	"context"
	"os"
	"testing"

	"github.com/nina-ai-dev/nina-live/plugin"
)

// NINA_HA_URL and NINA_HA_TOKEN (its file): the Settings' Test against a real Home Assistant.
func TestAgainstARealHomeAssistant(t *testing.T) {
	u, tok := os.Getenv("NINA_HA_URL"), os.Getenv("NINA_HA_TOKEN")
	if u == "" || tok == "" {
		t.Skip("NINA_HA_URL and NINA_HA_TOKEN not set")
	}
	got, err := ha{}.Test(context.Background(), plugin.Env{Config: map[string]any{"url": u, "token": tok}})
	if err != nil {
		t.Fatal(err)
	}
	t.Log(got)
}
