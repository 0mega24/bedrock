// Package tool is the core of a Nix-defined OpenTofu tool: it builds the config with Nix, plans it,
// saves the plan after the guards, and applies only that saved plan. A tool adds its own checks
// through Hooks and its own commands through Extra.
//
// The work folder is $<NAME>_DIR (default ${XDG_STATE_HOME:-$HOME/.local/state}/<name>):
// main.tf.json, the OpenTofu state and the saved plan.
package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

// Exit codes. plan uses 0 and 2 like `tofu plan -detailed-exitcode`.
const (
	exitOK      = 0
	exitFailed  = 1
	exitChanges = 2
	exitUsage   = 64
)

// Tool is what one tool on bedrock sets.
type Tool struct {
	// Name is the binary name, the prefix of messages ("slate: ...") and the work folder variable
	// (SLATE_DIR).
	Name string

	// PlanLong (empty: the core's text) is the long help of plan, for a tool whose checks differ.
	// PlanExample is its example line.
	PlanLong    string
	PlanExample string

	// Env names the provider token variables: plan and apply fail early when one is unset.
	Env []string

	// Hooks are the tool's own checks; all are optional.
	Hooks Hooks

	// ImportNoise (nil: none) reports a difference that the import of an unchanged object shows and
	// that has no effect on it, so the import guard does not refuse it.
	ImportNoise func(typ, key string, before, after json.RawMessage) bool

	// Extra are the tool's own commands.
	Extra []*cobra.Command
}

// Hooks are the places where a tool joins plan and apply.
type Hooks struct {
	// BeforePlan runs after tofu init, before tofu plan.
	BeforePlan func(ctx context.Context, w *Work, config []byte) error

	// Guard runs after the core guards. shown is `tofu show -json` of the saved plan.
	Guard func(ctx context.Context, w *Work, config []byte, shown []byte) error

	// AfterGuard may write a new config and plan again; it returns the config to hash. The guards
	// then run again on the new plan.
	AfterGuard func(ctx context.Context, w *Work, config []byte) ([]byte, error)

	// AfterApply runs also after a failed apply.
	AfterApply func(ctx context.Context, w *Work) error
}

// ExitCode is an error that a command of the tool returns to end with that exit code and no message,
// as quarry adopt does for a result that is not an error.
type ExitCode int

func (c ExitCode) Error() string { return fmt.Sprintf("exit code %d", int(c)) }

// UsageError marks a wrong command line, which exits with 64 and shows the usage. A command of the
// tool (Extra) returns it for its own wrong arguments.
type UsageError struct{ error }

// Usagef is the error of a command of the tool (Extra) for its own wrong arguments.
func Usagef(format string, args ...any) error {
	return UsageError{fmt.Errorf(format, args...)}
}

// Main runs the tool and exits.
func Main(t Tool) {
	// Ctrl-C goes to the whole process group: OpenTofu stops cleanly and saves its state, and the
	// tool waits for it instead of dying first.
	signal.Notify(make(chan os.Signal, 1), os.Interrupt)
	os.Exit(run(context.Background(), t, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, t Tool, args []string, stdout, stderr io.Writer) int {
	code := exitOK
	root := newRoot(&t, stdout, stderr, &code)
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		var exit ExitCode
		if errors.As(err, &exit) {
			return int(exit)
		}
		fmt.Fprintf(stderr, "%s: %v\n", t.Name, err)
		if errors.As(err, &UsageError{}) {
			fmt.Fprintln(stderr, root.UsageString())
			return exitUsage
		}
		return exitFailed
	}
	return code
}

// WorkDir is $<NAME>_DIR, else a folder of the tool in the user's state folder. A command of the
// tool (Extra) that works in the folder takes it from here.
func WorkDir(name string) (string, error) {
	if dir := os.Getenv(strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_DIR"); dir != "" {
		return dir, nil
	}
	if state := os.Getenv("XDG_STATE_HOME"); state != "" {
		return filepath.Join(state, name), nil
	}
	home := os.Getenv("HOME")
	if home == "" {
		return "", errors.New("HOME is not set; name the work folder in " + strings.ToUpper(name) + "_DIR")
	}
	return filepath.Join(home, ".local", "state", name), nil
}

// checkEnv fails when a provider variable is unset, before the tool builds or plans anything.
func (t *Tool) checkEnv() error {
	var unset []string
	for _, v := range t.Env {
		if os.Getenv(v) == "" {
			unset = append(unset, v)
		}
	}
	if len(unset) > 0 {
		return fmt.Errorf("%s not set; the provider needs it", strings.Join(unset, ", "))
	}
	return nil
}

func newRoot(t *Tool, stdout, stderr io.Writer, code *int) *cobra.Command {
	work := func() (Work, error) {
		dir, err := WorkDir(t.Name)
		return Work{Dir: dir, Stdout: stdout, Stderr: stderr, tool: t}, err
	}
	noArgs := func(what string) cobra.PositionalArgs {
		return func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return UsageError{fmt.Errorf("%s takes no arguments", what)}
			}
			return nil
		}
	}

	root := &cobra.Command{
		Use:           t.Name,
		Short:         "Plan and apply the OpenTofu configuration of " + t.Name,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return UsageError{fmt.Errorf("unknown command %q", args[0])}
			}
			return nil
		},
		RunE: func(*cobra.Command, []string) error {
			return UsageError{errors.New("name a command")}
		},
	}
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return UsageError{err} })

	planCmd := &cobra.Command{
		Use:   "plan NIX-BUILD-ARGS...",
		Short: "Build the config, plan it, and save the plan if it has changes and passes the guards",
		Long: `Build the config with nix build NIX-BUILD-ARGS..., plan it with OpenTofu, and save the plan.

Exits 0 when there is nothing to change, 2 when a plan with changes is saved, and 1 when it refuses:
an import that also changes or replaces what it imports, or a change that a check of the tool
refuses.`,
		Example: "  " + t.Name + " plan .#" + t.Name,
		// The arguments belong to nix build (--impure, --expr ...), so cobra must not parse them.
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
				return cmd.Help()
			}
			if len(args) == 0 {
				return UsageError{fmt.Errorf("plan needs the nix build arguments of the config, such as .#%s", t.Name)}
			}
			w, err := work()
			if err != nil {
				return err
			}
			changes, err := w.plan(cmd.Context(), args)
			if changes {
				*code = exitChanges
			}
			return err
		},
	}

	if t.PlanLong != "" {
		planCmd.Long = t.PlanLong
	}
	if t.PlanExample != "" {
		planCmd.Example = t.PlanExample
	}

	applyCmd := &cobra.Command{
		Use:   "apply",
		Short: "Apply the saved plan, only if the config did not change since the plan",
		Args:  noArgs("apply"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			w, err := work()
			if err != nil {
				return err
			}
			return w.apply(cmd.Context())
		},
	}

	root.AddCommand(planCmd, applyCmd, stateCmd(work, noArgs))
	root.AddCommand(t.Extra...)
	return root
}
