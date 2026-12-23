package machine

import (
	"encoding/json"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
)

// An option without a default has to be set; one whose default is null has not.
func TestDefaultOf(t *testing.T) {
	for text, want := range map[string]any{`{"type":"anything"}`: logic.Undefined, `{"type":"anything","default":null}`: nil, `{"type":"bool","default":false}`: false} {
		var o core.ModuleOption
		if err := json.Unmarshal([]byte(text), &o); err != nil {
			t.Fatal(err)
		}
		if got := defaultOf(o); got != want {
			t.Errorf("%s: %v, not %v", text, got, want)
		}
	}
}
