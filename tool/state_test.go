package tool

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeSops writes "enc" or "dec" plus the arguments' last word to stdout, or fails when SOPS_FAIL
// is set after it wrote part of the output, as a sops that dies would.
const fakeSops = `echo "partial"; [ -n "$SOPS_FAIL" ] && exit 1; echo "sops $1"`

func TestStateSave(t *testing.T) {
	dir, out := t.TempDir(), filepath.Join(t.TempDir(), "state.enc.json")
	log := fakeTools(t, map[string]string{"sops": fakeSops})
	if code, msg := runTool(t, Tool{}, dir, "state", "save", out); code != exitFailed || !strings.Contains(msg, "no state to save") {
		t.Errorf("save with no state = %d, %q", code, msg)
	}
	state := filepath.Join(dir, stateFile)
	if err := os.WriteFile(state, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	// A failed sops leaves the old file whole.
	t.Setenv("SOPS_FAIL", "1")
	if code, _ := runTool(t, Tool{}, dir, "state", "save", out); code != exitFailed {
		t.Errorf("save with a failed sops = %d, want %d", code, exitFailed)
	}
	if got, _ := os.ReadFile(out); string(got) != "old" {
		t.Errorf("a failed save changed FILE to %q", got)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(out), ".sops-*")); len(left) > 0 {
		t.Errorf("a failed save left %v", left)
	}

	t.Setenv("SOPS_FAIL", "")
	if code, msg := runTool(t, Tool{}, dir, "state", "save", out); code != exitOK {
		t.Fatalf("save = %d: %s", code, msg)
	}
	if got, _ := os.ReadFile(out); string(got) != "partial\nsops --encrypt\n" {
		t.Errorf("FILE = %q, want the output of sops", got)
	}
	want := "sops --encrypt --input-type json --output-type json --filename-override " + out + " " + state
	if got := calls(t, log); got[len(got)-1] != want {
		t.Errorf("sops call = %q, want %q", got[len(got)-1], want)
	}
}

func TestStateRestore(t *testing.T) {
	dir, in := t.TempDir(), filepath.Join(t.TempDir(), "state.enc.json")
	log := fakeTools(t, map[string]string{"sops": fakeSops})
	if code, msg := runTool(t, Tool{}, dir, "state", "restore", in); code != exitOK {
		t.Fatalf("restore = %d: %s", code, msg)
	}
	state := filepath.Join(dir, stateFile)
	if got, _ := os.ReadFile(state); string(got) != "partial\nsops --decrypt\n" {
		t.Errorf("state = %q, want the output of sops", got)
	}
	if info, _ := os.Stat(state); info.Mode().Perm() != 0o600 {
		t.Errorf("state mode = %v, want 0600", info.Mode().Perm())
	}
	if got := calls(t, log); !strings.HasSuffix(got[0], "--decrypt --input-type json --output-type json "+in) {
		t.Errorf("sops call = %q", got[0])
	}

	// A state that exists is never overwritten.
	if code, msg := runTool(t, Tool{}, dir, "state", "restore", in); code != exitFailed || !strings.Contains(msg, "refusing to restore") {
		t.Errorf("restore over a state = %d, %q", code, msg)
	}
	if got, _ := os.ReadFile(state); string(got) != "partial\nsops --decrypt\n" {
		t.Errorf("a refused restore changed the state to %q", got)
	}
}

func TestStateRestoreNeverReplaces(t *testing.T) {
	dir, in := t.TempDir(), filepath.Join(t.TempDir(), "state.enc.json")
	state := filepath.Join(dir, stateFile)
	// Another writer (not bedrock: the lock does not stop it) makes a state while sops runs.
	fakeTools(t, map[string]string{"sops": "echo other >" + state + "; echo restored"})
	if code, _ := runTool(t, Tool{}, dir, "state", "restore", in); code != exitFailed {
		t.Errorf("restore over a new state = %d, want %d", code, exitFailed)
	}
	if got, _ := os.ReadFile(state); string(got) != "other\n" {
		t.Errorf("restore replaced the new state: %q", got)
	}
}

func TestStatePassThrough(t *testing.T) {
	dir := t.TempDir()
	log := fakeTools(t, map[string]string{"tofu": "exit 0"})
	for _, verb := range []string{"list", "show", "rm", "mv"} {
		if code, msg := runTool(t, Tool{}, dir, "state", verb, "-x", "a.b"); code != exitOK {
			t.Fatalf("state %s = %d: %s", verb, code, msg)
		}
	}
	want := []string{
		"tofu -chdir=" + dir + " state list -x a.b",
		"tofu -chdir=" + dir + " state show -x a.b",
		"tofu -chdir=" + dir + " state rm -x a.b",
		"tofu -chdir=" + dir + " state mv -x a.b",
	}
	if got := calls(t, log); !slices.Equal(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
}

func TestStateRmTakesTheLock(t *testing.T) {
	dir := t.TempDir()
	fakeTools(t, map[string]string{"tofu": "exit 0"})
	unlock, err := Work{Dir: dir}.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	for verb, want := range map[string]int{"rm": exitFailed, "mv": exitFailed, "list": exitOK} {
		if code, msg := runTool(t, Tool{}, dir, "state", verb, "a"); code != want {
			t.Errorf("state %s with the folder locked = %d, want %d: %s", verb, code, want, msg)
		}
	}
}
