package tool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ImportChange is one entry of resource_changes in `tofu show -json` of a saved plan, with the
// whole before and after of the object.
type ImportChange struct {
	Address string `json:"address"`
	Type    string `json:"type"`
	Change  struct {
		Actions      []string                   `json:"actions"`
		Before       map[string]json.RawMessage `json:"before"`
		After        map[string]json.RawMessage `json:"after"`
		AfterUnknown map[string]json.RawMessage `json:"after_unknown"`
		Importing    *struct {
			ID string `json:"id"`
		} `json:"importing"`
	} `json:"change"`
}

// ImportBlock is one entry of the config's import list.
type ImportBlock struct {
	To string `json:"to"`
	ID string `json:"id"`
}

// importsWithChanges describes each object the plan imports and also changes, with the attributes
// that differ. An import must take the object as it is: a change in the same apply is how a
// mistake in the data reaches a live object. noise (nil: none) names differences that the import
// of an unchanged object shows and that have no effect on it.
func importsWithChanges(changes []ImportChange, noise func(typ, key string, before, after json.RawMessage) bool) []string {
	var lines []string
	for _, c := range changes {
		if c.Change.Importing == nil || slices.Equal(c.Change.Actions, []string{"no-op"}) {
			continue
		}
		var diffs []string
		for _, k := range ChangedKeys(c) {
			if noise == nil || !noise(c.Type, k, c.Change.Before[k], c.Change.After[k]) {
				diffs = append(diffs, fmt.Sprintf("%s %s -> %s", k, Compact(c.Change.Before[k]), Compact(c.Change.After[k])))
			}
		}
		// Noise is accepted only in an update; a replace would make the object again.
		if diffs == nil && slices.Equal(c.Change.Actions, []string{"update"}) {
			continue
		}
		line := fmt.Sprintf("%s (%s)", c.Address, strings.Join(c.Change.Actions, ", "))
		if diffs != nil {
			line += ": " + strings.Join(diffs, "; ")
		}
		lines = append(lines, line)
	}
	return lines
}

// ChangedKeys lists the attributes whose value differs between the before and after of a change.
func ChangedKeys(c ImportChange) []string {
	keys := slices.Sorted(maps.Keys(c.Change.Before))
	for k := range c.Change.After {
		if _, ok := c.Change.Before[k]; !ok {
			keys = append(keys, k)
		}
	}
	return slices.DeleteFunc(keys, func(k string) bool { return Compact(c.Change.Before[k]) == Compact(c.Change.After[k]) })
}

// Compact shows an attribute value on one line; the plan leaves out one known only after apply.
func Compact(v json.RawMessage) string {
	if len(v) == 0 {
		return "(known after apply)"
	}
	var b bytes.Buffer
	if json.Compact(&b, v) != nil {
		return string(v)
	}
	return b.String()
}
