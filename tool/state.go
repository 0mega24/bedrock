package tool

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"
)

// stateCmd is `state`: save and restore the state encrypted with sops, and pass the other state
// commands of OpenTofu through. sops comes from the user's PATH.
func stateCmd(work func() (Work, error), noArgs func(string) cobra.PositionalArgs) *cobra.Command {
	oneFile := func(what string) cobra.PositionalArgs {
		return func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return UsageError{fmt.Errorf("state %s takes one FILE", what)}
			}
			return nil
		}
	}
	state := &cobra.Command{
		Use:   "state",
		Short: "Save, restore and change the OpenTofu state",
		Args:  noArgs("state"),
		RunE: func(*cobra.Command, []string) error {
			return UsageError{errors.New("name a state command")}
		},
	}
	save := &cobra.Command{
		Use:   "save FILE",
		Short: "Encrypt the state with sops into FILE",
		Long: `Encrypt the state of the work folder with sops (from your PATH) into FILE. FILE is written
through a temporary file, so a failed sops never truncates it.`,
		Args: oneFile("save"),
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := work()
			if err != nil {
				return err
			}
			return w.saveState(cmd, args[0])
		},
	}
	restore := &cobra.Command{
		Use:   "restore FILE",
		Short: "Decrypt FILE with sops into the state of the work folder",
		Long:  "Decrypt FILE with sops (from your PATH) into the work folder. It refuses when a state exists there.",
		Args:  oneFile("restore"),
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := work()
			if err != nil {
				return err
			}
			return w.restoreState(cmd, args[0])
		},
	}
	state.AddCommand(save, restore)
	for _, verb := range []string{"list", "show", "rm", "mv"} {
		state.AddCommand(&cobra.Command{
			Use:   verb + " ARGS...",
			Short: "Run tofu state " + verb,
			// The arguments belong to tofu.
			DisableFlagParsing: true,
			RunE: func(cmd *cobra.Command, args []string) error {
				if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
					return cmd.Help()
				}
				w, err := work()
				if err != nil {
					return err
				}
				// rm and mv write the state, which a plan or an apply must not change at the same time.
				if verb == "rm" || verb == "mv" {
					unlock, err := w.lock()
					if err != nil {
						return err
					}
					defer unlock()
				}
				return w.Run(cmd.Context(), "tofu", append([]string{"-chdir=" + w.Dir, "state", verb}, args...)...)
			},
		})
	}
	return state
}

// saveState encrypts the state into file.
func (w Work) saveState(cmd *cobra.Command, file string) error {
	state := w.Path(stateFile)
	if _, err := os.Stat(state); err != nil {
		return fmt.Errorf("no state to save: %w", err)
	}
	return w.sopsInto(cmd, file, 0o644, true, "--encrypt", "--input-type", "json", "--output-type", "json",
		"--filename-override", file, state)
}

// restoreState decrypts file into the work folder, only where no state exists.
func (w Work) restoreState(cmd *cobra.Command, file string) error {
	if err := os.MkdirAll(w.Dir, 0o755); err != nil {
		return fmt.Errorf("make the work folder: %w", err)
	}
	unlock, err := w.lock()
	if err != nil {
		return err
	}
	defer unlock()
	state := w.Path(stateFile)
	if _, err := os.Stat(state); err == nil {
		return fmt.Errorf("refusing to restore: %s exists", state)
	}
	return w.sopsInto(cmd, state, 0o600, false, "--decrypt", "--input-type", "json", "--output-type", "json", file)
}

// sopsInto runs sops with the output going to a temporary file next to dest, then renames it to
// dest: a failed sops leaves dest as it was. Without replace, a dest that exists by then (made by
// a writer the lock does not stop) is an error and stays as it is.
func (w Work) sopsInto(cmd *cobra.Command, dest string, mode os.FileMode, replace bool, args ...string) error {
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".sops-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	c := exec.CommandContext(cmd.Context(), "sops", args...)
	c.Stdout, c.Stderr = tmp, w.Stderr
	err = c.Run()
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("sops %s: %w", args[0], err)
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	if replace {
		return os.Rename(tmp.Name(), dest)
	}
	if err := os.Link(tmp.Name(), dest); err != nil {
		return fmt.Errorf("refusing to restore: %w", err)
	}
	return nil
}
