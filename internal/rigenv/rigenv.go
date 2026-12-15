// Package rigenv (a copy of nina-live internal/rigenv; another module cannot import it there): what a rig test (her
// rules running on the built catalog) does when its machine lacks what it needs: metis-lang's metisc (METISC), the
// composition's built image. Under CI (CI set, as every CI service sets it) it fails, so a rig never passes by not
// running; only NINA_RIG_OPTIONAL=1 lets a CI job skip its rigs on purpose (the controller, 2026-12-15: the glow rig
// skipped silently on stale pins). Off CI it skips, as before: a machine without metisc runs the rest.
package rigenv

import (
	"os"
	"testing"
)

// Optional: whether a rig may skip here (off CI, or NINA_RIG_OPTIONAL=1).
func Optional() bool { return os.Getenv("CI") == "" || os.Getenv("NINA_RIG_OPTIONAL") == "1" }

// Missing: the rig cannot run, for why: skipped where that is allowed, else failed now, saying how to allow it.
func Missing(t testing.TB, why string) {
	t.Helper()
	if Optional() {
		t.Skip(why)
	}
	t.Fatalf("%s: under CI a rig runs or fails (set what it needs, or NINA_RIG_OPTIONAL=1 to skip it on purpose)", why)
}

// Metisc: METISC, or Missing when it is not set.
func Metisc(t testing.TB) string {
	t.Helper()
	m := os.Getenv("METISC")
	if m == "" {
		Missing(t, "METISC: metis-lang's metisc (./build.sh test sets it)")
	}
	return m
}
