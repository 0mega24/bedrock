package tool

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// The files in the work folder. main.tf.json and the state are OpenTofu's; the plan and its hash
// are what apply checks.
const (
	ConfigFile = "main.tf.json"
	PlanFile   = "plan.bin"
	HashFile   = "plan.sha256"
	stateFile  = "terraform.tfstate"
)

// Work runs the tools in one work folder, with their output going to the user.
type Work struct {
	Dir    string
	Stdout io.Writer
	Stderr io.Writer

	// The tool, for its messages and its hooks.
	tool *Tool
}

// name is the tool's name for messages; a Work made outside Main has none.
func (w Work) name() string {
	if w.tool == nil {
		return "bedrock"
	}
	return w.tool.Name
}

// plan builds the config with `nix build NIXARGS...`, plans it, and saves the plan when it has
// changes and passes the guards. It reports whether a plan with changes was saved.
func (w Work) plan(ctx context.Context, nixArgs []string) (bool, error) {
	if err := w.tool.checkEnv(); err != nil {
		return false, err
	}
	if err := os.MkdirAll(w.Dir, 0o755); err != nil {
		return false, fmt.Errorf("make the work folder: %w", err)
	}
	unlock, err := w.lock()
	if err != nil {
		return false, err
	}
	defer unlock()
	// Building the config also builds everything it names.
	built, err := w.Output(ctx, "nix", append([]string{"build", "--no-link", "--print-out-paths"}, nixArgs...)...)
	if err != nil {
		return false, err
	}
	src := strings.TrimSpace(built)
	if strings.Contains(src, "\n") {
		return false, fmt.Errorf("nix build %s gave more than one output; name the config alone", strings.Join(nixArgs, " "))
	}
	config, err := os.ReadFile(src)
	if err != nil {
		return false, fmt.Errorf("read the built config: %w", err)
	}
	if err := os.WriteFile(w.Path(ConfigFile), config, 0o644); err != nil {
		return false, fmt.Errorf("write %s: %w", ConfigFile, err)
	}
	w.dropPlan()

	if _, err := w.Output(ctx, "tofu", "-chdir="+w.Dir, "init", "-input=false"); err != nil {
		return false, err
	}
	if h := w.tool.Hooks.BeforePlan; h != nil {
		if err := h(ctx, &w, config); err != nil {
			return false, err
		}
	}
	changes, err := w.TofuPlan(ctx)
	if err != nil || !changes {
		w.dropPlan()
		return false, err
	}
	if err := w.guard(ctx, config); err != nil {
		w.dropPlan()
		return false, err
	}
	if h := w.tool.Hooks.AfterGuard; h != nil {
		before, _ := os.ReadFile(w.Path(PlanFile))
		held, err := h(ctx, &w, config)
		// The hook may plan again, with the same config or another: that plan passes the guards too.
		if err == nil {
			after, _ := os.ReadFile(w.Path(PlanFile))
			if !bytes.Equal(held, config) || !bytes.Equal(before, after) {
				err = w.guard(ctx, held)
			}
		}
		if err != nil {
			w.dropPlan()
			return false, err
		}
		config = held
	}
	if err := os.WriteFile(w.Path(HashFile), []byte(sha(config)+"\n"), 0o644); err != nil {
		w.dropPlan()
		return false, fmt.Errorf("write %s: %w", HashFile, err)
	}
	return true, nil
}

// apply applies the saved plan, only if main.tf.json is still the config it was made from.
func (w Work) apply(ctx context.Context) error {
	if err := w.tool.checkEnv(); err != nil {
		return err
	}
	noPlan := fmt.Errorf("no saved plan with changes; run %s plan first", w.name())
	unlock, err := w.lock()
	if errors.Is(err, os.ErrNotExist) {
		return noPlan
	}
	if err != nil {
		return err
	}
	defer unlock()
	want, err := os.ReadFile(w.Path(HashFile))
	if errors.Is(err, os.ErrNotExist) {
		return noPlan
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", HashFile, err)
	}
	config, err := os.ReadFile(w.Path(ConfigFile))
	if err != nil {
		return fmt.Errorf("read %s: %w", ConfigFile, err)
	}
	if strings.TrimSpace(string(want)) != sha(config) {
		return fmt.Errorf("%s changed after the plan; plan again", ConfigFile)
	}
	err = w.Run(ctx, "tofu", "-chdir="+w.Dir, "apply", "-input=false", PlanFile)
	// The hook runs also after a failed apply: what the apply did must be cleaned up either way.
	if h := w.tool.Hooks.AfterApply; h != nil {
		if herr := h(ctx, &w); herr != nil {
			return errors.Join(err, herr)
		}
	}
	if err != nil {
		return err
	}
	w.dropPlan()
	return nil
}

// guard refuses a saved plan that imports objects and changes them in one apply, then runs the
// tool's own guard.
func (w Work) guard(ctx context.Context, config []byte) error {
	shown, err := w.Output(ctx, "tofu", "-chdir="+w.Dir, "show", "-json", PlanFile)
	if err != nil {
		return err
	}
	var saved struct {
		ResourceChanges []ImportChange `json:"resource_changes"`
	}
	if err := json.Unmarshal([]byte(shown), &saved); err != nil {
		return fmt.Errorf("read the saved plan: %w", err)
	}
	if lines := importsWithChanges(saved.ResourceChanges, w.tool.ImportNoise); len(lines) > 0 {
		return fmt.Errorf("refusing to import objects and change them in one apply; make the data match the live object, adopt, then change it:\n  %s", strings.Join(lines, "\n  "))
	}
	if h := w.tool.Hooks.Guard; h != nil {
		return h(ctx, &w, config, []byte(shown))
	}
	return nil
}

// PushState writes a state to the work folder as name and pushes it with tofu state push ARGS.
func (w Work) PushState(ctx context.Context, name string, state []byte, args ...string) error {
	if err := os.WriteFile(w.Path(name), state, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	defer os.Remove(w.Path(name))
	return w.Run(ctx, "tofu", append([]string{"-chdir=" + w.Dir, "state", "push"}, append(args, name)...)...)
}

// TofuPlan saves a plan and reports whether it has changes (tofu's -detailed-exitcode 2).
func (w Work) TofuPlan(ctx context.Context) (bool, error) {
	err := w.Run(ctx, "tofu", "-chdir="+w.Dir, "plan", "-input=false", "-detailed-exitcode", "-out="+PlanFile)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 2 {
		return true, nil
	}
	return false, err
}

func sha(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// lock holds the work folder for one plan, apply or state change, until the returned func runs.
// Another run in the same folder would change the state under it.
func (w Work) lock() (func(), error) {
	dir, err := os.Open(w.Dir)
	if err != nil {
		return nil, fmt.Errorf("open the work folder: %w", err)
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		dir.Close()
		return nil, fmt.Errorf("another %s run changes %s: %w", w.name(), w.Dir, err)
	}
	return func() { dir.Close() }, nil
}

// Path is a file in the work folder.
func (w Work) Path(name string) string { return filepath.Join(w.Dir, name) }

// dropPlan removes a saved plan, so apply never runs one that did not pass.
func (w Work) dropPlan() {
	_ = os.Remove(w.Path(PlanFile))
	_ = os.Remove(w.Path(HashFile))
}

// Run runs a tool with its output going to the user.
func (w Work) Run(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = w.Stdout, w.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, verb(args), err)
	}
	return nil
}

// Output runs a tool and returns its standard output; its errors go to the user.
func (w Work) Output(ctx context.Context, name string, args ...string) (string, error) {
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &out, w.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w", name, verb(args), err)
	}
	return out.String(), nil
}

// verb names the subcommand of a tool call for error messages, past tofu's -chdir.
func verb(args []string) string {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return ""
}
