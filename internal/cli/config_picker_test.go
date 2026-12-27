package cli

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestConfigPicker(t *testing.T) {
	for _, tc := range []struct {
		name      string
		keys      []rune
		active    string
		confirmed bool
	}{
		{"default", []rune{tea.KeyEnter}, "config.toml", true},
		{"second", []rune{tea.KeyDown, tea.KeyEnter}, "config.dvk", true},
		{"third", []rune{tea.KeyDown, tea.KeyDown, tea.KeyDown, tea.KeyEnter}, "config.dvorakz", true},
		{"back", []rune{tea.KeyDown, tea.KeyUp, tea.KeyUp, tea.KeyEnter}, "config.toml", true},
		{"cancel", []rune{tea.KeyEsc}, "config.toml", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			picker := &configPicker{paths: []string{"config.toml", "config.dvk", "config.dvorakz"}}
			var exit tea.Cmd
			for _, key := range tc.keys {
				_, exit = picker.Update(tea.KeyPressMsg{Code: key})
			}
			if exit == nil || picker.confirmed != tc.confirmed {
				t.Fatalf("exit = %t, confirmed = %t", exit != nil, picker.confirmed)
			}
			if view := picker.View().Content; !strings.Contains(view, "› "+tc.active) {
				t.Errorf("expected active item %q in %q", tc.active, view)
			}
		})
	}
}
