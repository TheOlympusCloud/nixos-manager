package logic

import (
	"slices"
	"testing"
)

func TestRecipes(t *testing.T) {
	var ids []string
	for _, r := range Recipes {
		ids = append(ids, r.ID)
		eq(t, r.Settings[0].Value, true)
		for _, s := range r.Settings {
			switch s.Value.(type) {
			case string, bool, int:
			default:
				t.Errorf("%s: not a scalar: %#v", r.ID, s.Value)
			}
			texts, _ := segTexts(OptionSegments(PathName(s.Path)))
			eq(t, texts, s.Path)
		}
	}
	slices.Sort(ids)
	eq(t, len(slices.Compact(ids)), len(Recipes))
}

func TestCategories(t *testing.T) {
	eq(t, Categories[0], Recipes[0].Category)
	eq(t, len(slices.Compact(slices.Sorted(slices.Values(Categories)))), len(Categories))
}
