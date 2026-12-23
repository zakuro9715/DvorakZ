package keyboard

import (
	"slices"

	"github.com/zakuro9715/DvorakZ/keys"
)

type toggledLayer struct {
	trigger keys.Key
	layer   string
}

type layerStack struct {
	base    string
	app     string // Overrides base while a configured application has the focus.
	appSeq  uint64 // Identifies the current selection of app.
	toggled []toggledLayer
}

func (s *layerStack) active(defaultLayer string) string {
	if n := len(s.toggled); n > 0 {
		return s.toggled[n-1].layer
	}
	return s.baseName(defaultLayer)
}

func (s *layerStack) baseName(defaultLayer string) string {
	if s.app != "" {
		return s.app
	}
	if s.base != "" {
		return s.base
	}
	return defaultLayer
}

func (s *layerStack) toggledNames() []string {
	if len(s.toggled) == 0 {
		return nil
	}
	names := make([]string, len(s.toggled))
	for i, tl := range s.toggled {
		names[i] = tl.layer
	}
	return names
}

func (s *layerStack) selectApp(layer string) {
	s.app = layer
	s.appSeq++
}

// switchTo changes the base layer. It overrides the application layer only if appSeq,
// taken when the key was pressed, is still current.
func (s *layerStack) switchTo(layer string, appSeq uint64) {
	s.base = layer
	if appSeq == s.appSeq {
		s.app = ""
	}
}

func (s *layerStack) toggle(trigger keys.Key, layer string) {
	s.toggled = append(s.toggled, toggledLayer{trigger: trigger, layer: layer})
}

func (s *layerStack) prioritize(trigger keys.Key) bool {
	last := len(s.toggled) - 1
	i := slices.IndexFunc(s.toggled, func(tl toggledLayer) bool {
		return tl.trigger == trigger
	})
	if i >= 0 && i < last {
		entry := s.toggled[i]
		copy(s.toggled[i:], s.toggled[i+1:])
		s.toggled[last] = entry
		return true
	}
	return false
}

func (s *layerStack) releaseTrigger(trigger keys.Key) {
	s.toggled = slices.DeleteFunc(s.toggled, func(tl toggledLayer) bool {
		return tl.trigger == trigger
	})
}

func (s *layerStack) prune(valid map[string]compiledLayer) {
	if s.base != "" {
		if _, ok := valid[s.base]; !ok {
			s.base = ""
		}
	}
	s.toggled = slices.DeleteFunc(s.toggled, func(tl toggledLayer) bool {
		_, ok := valid[tl.layer]
		return !ok
	})
}

func (s *layerStack) clearToggles() {
	clear(s.toggled)
	s.toggled = s.toggled[:0]
}
