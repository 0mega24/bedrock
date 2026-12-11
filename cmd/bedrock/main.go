// Command bedrock is the tool for a config with no Go code of its own. The Nix wrapper of the
// package sets BEDROCK_TOOL (the tool's name) and BEDROCK_ENV (space-separated names of the
// provider variables that must be set).
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/0mega24/bedrock/tool"
)

func main() {
	t, err := fromEnv(os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bedrock: %v\n", err)
		os.Exit(1)
	}
	tool.Main(t)
}

func fromEnv(getenv func(string) string) (tool.Tool, error) {
	name := getenv("BEDROCK_TOOL")
	if name == "" {
		return tool.Tool{}, errors.New("BEDROCK_TOOL is not set; run the tool through its Nix package")
	}
	return tool.Tool{Name: name, Env: strings.Fields(getenv("BEDROCK_ENV"))}, nil
}
