package binding

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nina-ai-dev/nina-live/plugin"
	"github.com/nina-ai-dev/nina-live/setup"
)

// IntegrationsFor: the plugin's step in her guided setup (moved from nina-live setup/, 2026-12-03): Home Assistant's
// long-lived token, checked against its API and kept in the plugin's settings folder (where its card keeps it too).
func (ha) IntegrationsFor(env plugin.Env) []setup.Integration {
	file := ""
	if env.ConfigDir != "" {
		file = filepath.Join(env.ConfigDir, "token")
	}
	url := strings.TrimRight(Of(env).URL, "/")
	check := func(ctx context.Context, s *setup.Setup, value string) setup.Result {
		k, given := setup.KeyOr(value, file)
		if k == "" {
			return setup.Missing("the Home Assistant token", file)
		}
		code, _, err := s.Get(ctx, url+"/api/", map[string]string{"Authorization": "Bearer " + k})
		switch {
		case err != nil:
			return setup.Result{Detail: "Home Assistant is not reachable: " + err.Error()}
		case code == 200:
			return setup.Result{OK: true, Detail: setup.Answers(given, "Home Assistant token")}
		}
		return setup.Result{Detail: fmt.Sprintf("Home Assistant refused the token (HTTP %d)", code),
			Hint: "Home Assistant refused that token. Make a new long-lived token on your profile's security page, copy it at once, and paste it here."}
	}
	save := func(_ *setup.Setup, value string) error {
		if file == "" {
			return fmt.Errorf("no settings folder for the plugin")
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return err
		}
		return setup.WriteFile(file, []byte(strings.TrimSpace(value)+"\n"))
	}
	return []setup.Integration{{ID: "home_assistant", Title: "Home Assistant", Hidden: true, Optional: true,
		Why: "the home's devices and sensors (lights, climate, music, presence)",
		Steps: []setup.Step{{
			ID: "token", Title: "A long-lived token", Input: "secret", URL: url + "/profile/security",
			Text: "Long-lived access tokens: Create token, name Nina, copy it at once, paste here.",
			Say: "In Home Assistant's security page of your profile, scroll to Long-lived access tokens and press Create token. Name it Nina, copy it at once, " +
				"it is shown only once, and paste it into my settings.",
			Check: check, Save: save,
		}}}}
}
