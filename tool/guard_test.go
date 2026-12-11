package tool

import (
	"encoding/json"
	"slices"
	"testing"
)

const shownImports = `[
  {"address": "t_a.a", "type": "t_a", "change": {"actions": ["no-op"],
    "before": {"id": 241}, "after": {"id": 241}, "importing": {"id": "x/241"}}},
  {"address": "t_b.b", "type": "t_b", "change": {"actions": ["update"],
    "before": {"id": 242, "memory": [{"size": 512}]},
    "after": {"id": 242, "memory": [{"size": 1024}]}, "importing": {"id": "x/242"}}},
  {"address": "t_b.c", "type": "t_b", "change": {"actions": ["update"],
    "before": {"id": 243, "timeout": 30}, "after": {"id": 243, "timeout": null}, "importing": {"id": "x/243"}}},
  {"address": "t_b.d", "type": "t_b", "change": {"actions": ["delete", "create"],
    "before": {"timeout": 30}, "after": {"timeout": null}, "importing": {"id": "x/244"}}},
  {"address": "t_b.e", "type": "t_b", "change": {"actions": ["update"],
    "before": {"id": 1}, "after": {"id": 2}}}
]`

func importChanges(t *testing.T) []ImportChange {
	t.Helper()
	var changes []ImportChange
	if err := json.Unmarshal([]byte(shownImports), &changes); err != nil {
		t.Fatal(err)
	}
	return changes
}

func TestImportsWithChanges(t *testing.T) {
	// With no noise function every difference counts.
	want := []string{
		`t_b.b (update): memory [{"size":512}] -> [{"size":1024}]`,
		`t_b.c (update): timeout 30 -> null`,
		`t_b.d (delete, create): timeout 30 -> null`,
	}
	if got := importsWithChanges(importChanges(t), nil); !slices.Equal(got, want) {
		t.Errorf("importsWithChanges(nil) = %q, want %q", got, want)
	}

	// Noise is accepted in an update; a replace of the same keys is still refused.
	noise := func(_, key string, _, _ json.RawMessage) bool { return key == "timeout" }
	want = []string{
		`t_b.b (update): memory [{"size":512}] -> [{"size":1024}]`,
		`t_b.d (delete, create)`,
	}
	if got := importsWithChanges(importChanges(t), noise); !slices.Equal(got, want) {
		t.Errorf("importsWithChanges(noise) = %q, want %q", got, want)
	}
}

func TestChangedKeys(t *testing.T) {
	c := importChanges(t)[1]
	if got, want := ChangedKeys(c), []string{"memory"}; !slices.Equal(got, want) {
		t.Errorf("ChangedKeys() = %q, want %q", got, want)
	}
	c = importChanges(t)[2]
	c.Change.After["extra"] = json.RawMessage("1")
	if got, want := ChangedKeys(c), []string{"timeout", "extra"}; !slices.Equal(got, want) {
		t.Errorf("ChangedKeys() = %q, want %q", got, want)
	}
}

func TestCompact(t *testing.T) {
	if got := Compact(json.RawMessage("{ \"a\": [1,  2] }")); got != `{"a":[1,2]}` {
		t.Errorf("Compact() = %q", got)
	}
	if got := Compact(nil); got != "(known after apply)" {
		t.Errorf("Compact(nil) = %q", got)
	}
}
