package keyboard

import (
	"slices"

	"github.com/zakuro9715/DvorakZ/keys"
)

type toggledLayer struct {
	trigger keys.Key
	layer   string
}

type startingApp struct {
	seq      uint64 // The value of layerStack.seq when the window got the focus.
	layer    string
	layerSeq uint64 // The value of layerStack.seq when layer was selected.
	manual   bool   // Whether a layer-switch overrode layer.
	same     bool   // Whether the entry is that of the last identified application.
}

type layerStack struct {
	base     string
	app      string       // Overrides base while a configured application has the focus.
	appSeq   uint64       // The value of seq when app was selected.
	seq      uint64       // Counts selections. Each key press remembers its value.
	starting *startingApp // Hides app until the focused application is identified.
	toggled  []toggledLayer
}

func (s *layerStack) active(defaultLayer string) string {
	if n := len(s.toggled); n > 0 {
		return s.toggled[n-1].layer
	}
	return s.baseName(defaultLayer)
}

func (s *layerStack) baseName(defaultLayer string) string {
	app := s.app
	if s.starting != nil {
		app = s.starting.layer
	}
	if app != "" {
		return app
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
	s.seq++
	s.app = layer
	s.appSeq = s.seq
}

// startApp hides app while the focused application is starting. SameEntry reports that app
// belongs to the same entry, so a manual switch is kept. Continued reports that
// only the entry of the starting application changed.
func (s *layerStack) startApp(layer string, sameEntry, continued bool) {
	s.seq++
	if sameEntry {
		layer = s.app
	}
	starting := &startingApp{seq: s.seq, layer: layer, layerSeq: s.seq, same: sameEntry}
	if continued {
		starting.seq = s.starting.seq
	}
	s.starting = starting
}

// identifyApp ends the start of an application. If continued, layer switches pressed
// since startApp apply to the identified application.
func (s *layerStack) identifyApp(layer string, sameEntry, continued bool) {
	starting := s.starting
	s.starting = nil
	if !sameEntry {
		s.selectApp(layer)
	}
	if !continued {
		return
	}
	s.appSeq = min(s.appSeq, starting.layerSeq)
	if starting.manual {
		s.app = ""
	}
}

// switchTo changes the base layer. It overrides an application layer only if that
// layer was already selected at seq, when the key was pressed.
func (s *layerStack) switchTo(layer string, seq uint64) {
	s.base = layer
	switch {
	case s.starting != nil && seq >= s.starting.seq:
		if seq >= s.starting.layerSeq {
			s.starting.layer = ""
			s.starting.manual = true
		}
	case seq >= s.appSeq:
		s.app = ""
		if s.starting != nil && s.starting.same {
			s.starting.layer = ""
		}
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
