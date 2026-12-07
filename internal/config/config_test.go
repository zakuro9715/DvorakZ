package config

import (
	"reflect"
	"testing"

	"github.com/zakuro9715/DvorakZ/internal/keys"
)

func TestActionScopeLookup(t *testing.T) {
	local := Action{Kind: SendKeysAction, Keys: []keys.Key{{ScanCode: 1}}}
	global := Action{Kind: NoopAction}
	multi := Action{
		Kind: MultiAction,
		Actions: []Action{
			local,
			{Kind: LayerSwitchAction, Layer: "base"},
			{Kind: LayerToggleAction, Layer: "alt"},
		},
	}
	scope := ActionScope{
		Local:  Actions{"local": local, "shared": local, "multi": multi},
		Global: Actions{"global": global, "shared": global},
	}

	tests := []struct {
		name   string
		lookup string
		want   Action
		ok     bool
	}{
		{name: "local", lookup: "local", want: local, ok: true},
		{name: "global", lookup: "global", want: global, ok: true},
		{name: "local shadows global", lookup: "shared", want: local, ok: true},
		{name: "multi", lookup: "multi", want: multi, ok: true},
		{name: "missing", lookup: "missing", ok: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := scope.Lookup(test.lookup)
			if !reflect.DeepEqual(got, test.want) || ok != test.ok {
				t.Fatalf("Lookup(%q) = (%#v, %t), want (%#v, %t)", test.lookup, got, ok, test.want, test.ok)
			}
		})
	}
}
