package main

import (
	"slices"
	"testing"
)

func TestFromEnv(t *testing.T) {
	env := map[string]string{"BEDROCK_TOOL": "slate", "BEDROCK_ENV": "A_TOKEN  B_URL"}
	tl, err := fromEnv(func(k string) string { return env[k] })
	if err != nil || tl.Name != "slate" || !slices.Equal(tl.Env, []string{"A_TOKEN", "B_URL"}) {
		t.Errorf("fromEnv() = %+v, %v, want slate with two variables", tl, err)
	}
	delete(env, "BEDROCK_ENV")
	if tl, err = fromEnv(func(k string) string { return env[k] }); err != nil || len(tl.Env) != 0 {
		t.Errorf("fromEnv() with no BEDROCK_ENV = %+v, %v, want no variables", tl, err)
	}
	delete(env, "BEDROCK_TOOL")
	if _, err = fromEnv(func(k string) string { return env[k] }); err == nil {
		t.Error("fromEnv() with no BEDROCK_TOOL gave no error")
	}
}
