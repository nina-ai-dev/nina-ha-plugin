package rigenv

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestARigWithoutItsMachine is run by the test below in a child process, as a rig without METISC would be.
func TestARigWithoutItsMachine(t *testing.T) {
	if os.Getenv("RIGENV_CHILD") != "1" {
		t.Skip("run by TestUnderCIARigWithoutMetiscFails")
	}
	Metisc(t)
	t.Log("ran")
}

// UNDER CI A RIG WITHOUT METISC FAILS (CONTROL for the silent skip): with CI=true and METISC unset it fails, naming
// METISC; with NINA_RIG_OPTIONAL=1 beside it, or off CI, it skips.
func TestUnderCIARigWithoutMetiscFails(t *testing.T) {
	run := func(env ...string) (string, error) {
		c := exec.Command(os.Args[0], "-test.run", "^TestARigWithoutItsMachine$", "-test.v")
		c.Env = append(os.Environ(), "RIGENV_CHILD=1", "METISC=", "CI=", "NINA_RIG_OPTIONAL=")
		c.Env = append(c.Env, env...)
		out, err := c.CombinedOutput()
		return string(out), err
	}
	if out, err := run("CI=true"); err == nil || !strings.Contains(out, "METISC") || !strings.Contains(out, "--- FAIL") {
		t.Errorf("CONTROL: under CI without METISC: %v\n%s", err, out)
	}
	for _, env := range [][]string{{"CI=true", "NINA_RIG_OPTIONAL=1"}, {}} {
		if out, err := run(env...); err != nil || !strings.Contains(out, "--- SKIP") {
			t.Errorf("%v: want a skip: %v\n%s", env, err, out)
		}
	}
}
