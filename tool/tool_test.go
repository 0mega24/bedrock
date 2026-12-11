package tool

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// fakeTools puts shell scripts for the named tools first on PATH. Each call's arguments go to the
// returned log, one line each; then the script's body runs ($2 $3 is the subcommand past -chdir).
func fakeTools(t *testing.T, bodies map[string]string) string {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	for name, body := range bodies {
		script := "#!/bin/sh\necho \"" + name + " $*\" >>" + log + "\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	return log
}

func calls(t *testing.T, log string) []string {
	t.Helper()
	raw, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

// planTools fakes nix (it prints the path of a config file) and tofu (plan exits with code 2 and
// show prints the shown plan).
func planTools(t *testing.T, shown string) string {
	t.Helper()
	files := t.TempDir()
	config, plan := filepath.Join(files, "main.tf.json"), filepath.Join(files, "shown.json")
	for file, body := range map[string]string{config: `{"v": 1}`, plan: shown} {
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return fakeTools(t, map[string]string{
		"nix":  "echo " + config,
		"tofu": `case "$2" in plan) exit 2 ;; show) cat ` + plan + ` ;; esac`,
	})
}

// runTool runs the tool "bedrock-test" with its work folder in dir.
func runTool(t *testing.T, tl Tool, dir string, args ...string) (int, string) {
	t.Helper()
	t.Setenv("BEDROCK_TEST_DIR", dir)
	var out bytes.Buffer
	tl.Name = "bedrock-test"
	return run(context.Background(), tl, args, &out, &out), out.String()
}

const noImports = `{"resource_changes": []}`

func TestPlanOrder(t *testing.T) {
	log := planTools(t, noImports)
	var order []string
	tl := Tool{Hooks: Hooks{
		BeforePlan: func(_ context.Context, _ *Work, config []byte) error {
			order = append(order, "before "+string(config))
			return nil
		},
		Guard: func(_ context.Context, _ *Work, _ []byte, shown []byte) error {
			order = append(order, "guard "+string(shown))
			return nil
		},
		AfterGuard: func(_ context.Context, _ *Work, config []byte) ([]byte, error) {
			order = append(order, "after")
			return config, nil
		},
	}}
	dir := filepath.Join(t.TempDir(), "work")
	code, out := runTool(t, tl, dir, "plan", ".#x")
	if code != exitChanges {
		t.Fatalf("plan exit = %d, want %d: %s", code, exitChanges, out)
	}
	want := []string{
		"nix build --no-link --print-out-paths .#x",
		"tofu -chdir=" + dir + " init -input=false",
		"tofu -chdir=" + dir + " plan -input=false -detailed-exitcode -out=plan.bin",
		"tofu -chdir=" + dir + " show -json plan.bin",
	}
	if got := calls(t, log); !slices.Equal(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
	if want := []string{`before {"v": 1}`, "guard " + noImports, "after"}; !slices.Equal(order, want) {
		t.Errorf("hooks = %q, want %q", order, want)
	}
	if _, err := os.Stat(filepath.Join(dir, HashFile)); err != nil {
		t.Errorf("plan wrote no %s: %v", HashFile, err)
	}
}

func TestPlanGuardsAgainAfterANewConfig(t *testing.T) {
	planTools(t, noImports)
	guards := 0
	tl := Tool{Hooks: Hooks{
		Guard: func(context.Context, *Work, []byte, []byte) error { guards++; return nil },
		AfterGuard: func(context.Context, *Work, []byte) ([]byte, error) {
			return []byte(`{"v": 2}`), nil
		},
	}}
	dir := t.TempDir()
	if code, out := runTool(t, tl, dir, "plan", ".#x"); code != exitChanges {
		t.Fatalf("plan exit = %d: %s", code, out)
	}
	if guards != 2 {
		t.Errorf("the Guard hook ran %d times, want 2 (the plan, and the plan of the new config)", guards)
	}
	hash, err := os.ReadFile(filepath.Join(dir, HashFile))
	if err != nil || strings.TrimSpace(string(hash)) != sha([]byte(`{"v": 2}`)) {
		t.Errorf("%s = %q (%v), want the hash of the new config", HashFile, hash, err)
	}
}

func TestPlanGuardsAgainAfterANewPlan(t *testing.T) {
	planTools(t, noImports)
	guards := 0
	tl := Tool{Hooks: Hooks{
		Guard: func(context.Context, *Work, []byte, []byte) error { guards++; return nil },
		// A hook that plans again with the same config: the new saved plan must pass the guards.
		AfterGuard: func(_ context.Context, w *Work, config []byte) ([]byte, error) {
			return config, os.WriteFile(w.Path(PlanFile), []byte("another plan"), 0o644)
		},
	}}
	if code, out := runTool(t, tl, t.TempDir(), "plan", ".#x"); code != exitChanges {
		t.Fatalf("plan exit = %d: %s", code, out)
	}
	if guards != 2 {
		t.Errorf("the Guard hook ran %d times, want 2 (the plan, and the new plan)", guards)
	}
}

func TestPlanRefusesAnImportThatChanges(t *testing.T) {
	const shown = `{"resource_changes": [{"address": "a.b", "change": {"actions": ["update"],
		"before": {"k": 1}, "after": {"k": 2}, "importing": {"id": "x"}}}]}`
	planTools(t, shown)
	dir := t.TempDir()
	code, out := runTool(t, Tool{}, dir, "plan", ".#x")
	if code != exitFailed || !strings.Contains(out, "bedrock-test: refusing to import objects and change them in one apply") ||
		!strings.Contains(out, "a.b (update): k 1 -> 2") {
		t.Errorf("plan = %d, %q, want the refusal", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, PlanFile)); !os.IsNotExist(err) {
		t.Errorf("a refused plan stays saved: %v", err)
	}
}

func TestPlanNoChanges(t *testing.T) {
	fakeTools(t, map[string]string{"nix": "echo /dev/null", "tofu": "exit 0"})
	code, out := runTool(t, Tool{}, t.TempDir(), "plan", ".#x")
	if code != exitOK {
		t.Errorf("plan with no changes = %d, want 0: %s", code, out)
	}
}

func TestEnvCheck(t *testing.T) {
	log := fakeTools(t, map[string]string{"nix": "exit 1", "tofu": "exit 1"})
	t.Setenv("BEDROCK_TEST_TOKEN", "")
	t.Setenv("BEDROCK_TEST_URL", "https://example.com")
	tl := Tool{Env: []string{"BEDROCK_TEST_TOKEN", "BEDROCK_TEST_URL"}}
	for _, args := range [][]string{{"plan", ".#x"}, {"apply"}} {
		code, out := runTool(t, tl, t.TempDir(), args...)
		if code != exitFailed || !strings.Contains(out, "BEDROCK_TEST_TOKEN not set") || strings.Contains(out, "BEDROCK_TEST_URL") {
			t.Errorf("%v = %d, %q, want an error for the token only", args, code, out)
		}
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Errorf("a tool ran before the env check: %q", calls(t, log))
	}
}

func TestApply(t *testing.T) {
	dir := t.TempDir()
	if code, out := runTool(t, Tool{}, dir, "apply"); code != exitFailed || !strings.Contains(out, "run bedrock-test plan first") {
		t.Errorf("apply with no plan = %d, %q", code, out)
	}
	log := fakeTools(t, map[string]string{"tofu": `case "$2" in apply) exit ${APPLY_EXIT:-0} ;; esac`})
	var afterApply int
	tl := Tool{Hooks: Hooks{AfterApply: func(context.Context, *Work) error { afterApply++; return nil }}}
	for file, body := range map[string]string{ConfigFile: `{"v": 1}`, PlanFile: "plan", HashFile: sha([]byte(`{"v": 1}`)) + "\n"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// A config that changed after the plan is not applied.
	if err := os.WriteFile(filepath.Join(dir, ConfigFile), []byte(`{"v": 2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := runTool(t, tl, dir, "apply"); code != exitFailed || !strings.Contains(out, "changed after the plan") {
		t.Errorf("apply of a changed config = %d, %q", code, out)
	}
	if err := os.WriteFile(filepath.Join(dir, ConfigFile), []byte(`{"v": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// A failed apply keeps the plan and still runs the hook.
	t.Setenv("APPLY_EXIT", "1")
	if code, _ := runTool(t, tl, dir, "apply"); code != exitFailed || afterApply != 1 {
		t.Errorf("failed apply: exit %d, AfterApply ran %d times, want 1 and 1", code, afterApply)
	}
	if _, err := os.Stat(filepath.Join(dir, PlanFile)); err != nil {
		t.Errorf("a failed apply dropped the plan: %v", err)
	}

	t.Setenv("APPLY_EXIT", "0")
	if code, out := runTool(t, tl, dir, "apply"); code != exitOK || afterApply != 2 {
		t.Errorf("apply: exit %d (%s), AfterApply ran %d times, want 0 and 2", code, out, afterApply)
	}
	if _, err := os.Stat(filepath.Join(dir, PlanFile)); !os.IsNotExist(err) {
		t.Errorf("a applied plan stays saved: %v", err)
	}
	if got := calls(t, log); !slices.Contains(got, "tofu -chdir="+dir+" apply -input=false plan.bin") {
		t.Errorf("calls = %q, want the apply of the saved plan", got)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{}, {"nope"}, {"plan"}, {"apply", "x"}, {"state", "save"}, {"state"}} {
		if code, out := runTool(t, Tool{}, t.TempDir(), args...); code != exitUsage {
			t.Errorf("%v = %d, want %d: %s", args, code, exitUsage, out)
		}
	}
}

func TestExtraCommand(t *testing.T) {
	tl := Tool{Extra: []*cobra.Command{{Use: "hello", RunE: func(*cobra.Command, []string) error { return nil }}}}
	if code, out := runTool(t, tl, t.TempDir(), "hello"); code != exitOK {
		t.Errorf("an extra command = %d: %s", code, out)
	}
}

func TestWorkDir(t *testing.T) {
	t.Setenv("MY_TOOL_DIR", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "/home/u")
	if got, err := WorkDir("my-tool"); err != nil || got != "/home/u/.local/state/my-tool" {
		t.Errorf("WorkDir() = %q, %v", got, err)
	}
	t.Setenv("XDG_STATE_HOME", "/state")
	if got, _ := WorkDir("my-tool"); got != "/state/my-tool" {
		t.Errorf("WorkDir() with XDG_STATE_HOME = %q", got)
	}
	t.Setenv("MY_TOOL_DIR", "/here")
	if got, _ := WorkDir("my-tool"); got != "/here" {
		t.Errorf("WorkDir() with MY_TOOL_DIR = %q", got)
	}
	t.Setenv("MY_TOOL_DIR", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "")
	if _, err := WorkDir("my-tool"); err == nil {
		t.Error("WorkDir() with no HOME gave no error")
	}
}

func TestLock(t *testing.T) {
	w := Work{Dir: t.TempDir()}
	unlock, err := w.lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.lock(); err == nil {
		t.Error("lock() took a work folder that another run holds")
	}
	unlock()
	unlock, err = w.lock()
	if err != nil {
		t.Errorf("lock() after unlock: %v", err)
	} else {
		unlock()
	}
}

func TestExtraCommandExitCode(t *testing.T) {
	tl := Tool{Extra: []*cobra.Command{{Use: "hello", RunE: func(*cobra.Command, []string) error { return ExitCode(3) }}}}
	if code, out := runTool(t, tl, t.TempDir(), "hello"); code != 3 || out != "" {
		t.Errorf("ExitCode(3) = %d, output %q; want 3 and no output", code, out)
	}
}

func TestPlanHelpOfTheTool(t *testing.T) {
	tl := Tool{PlanLong: "Plan the fleet.", PlanExample: "  bedrock-test plan .#fleet"}
	_, out := runTool(t, tl, t.TempDir(), "plan", "--help")
	for _, want := range []string{"Plan the fleet.", "bedrock-test plan .#fleet"} {
		if !strings.Contains(out, want) {
			t.Errorf("plan --help lacks %q:\n%s", want, out)
		}
	}
	_, out = runTool(t, Tool{}, t.TempDir(), "plan", "--help")
	if !strings.Contains(out, "bedrock-test plan .#bedrock-test") {
		t.Errorf("plan --help of a tool with no text of its own lacks the default example:\n%s", out)
	}
}

func TestExtraCommandUsage(t *testing.T) {
	tl := Tool{Extra: []*cobra.Command{{Use: "hello", RunE: func(*cobra.Command, []string) error { return Usagef("hello takes %d arguments", 0) }}}}
	if code, out := runTool(t, tl, t.TempDir(), "hello"); code != exitUsage || !strings.Contains(out, "hello takes 0 arguments") {
		t.Errorf("Usagef = %d: %s", code, out)
	}
}
