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
	base      string
	app       string // Overrides base while a configured application has the focus.
	appSeq    uint64 // The value of seq from which a layer-switch overrides app.
	switchSeq uint64 // The latest value of seq at which an applied layer-switch was pressed.
	seq       uint64 // Counts focus changes and selections. Each key press remembers its value.
	toggled   []toggledLayer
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

func (s *layerStack) nextSeq() uint64 {
	s.seq++
	return s.seq
}

// selectApp selects the layer of the application focused at seq, unless a
// layer-switch pressed since then was already applied.
func (s *layerStack) selectApp(layer string, seq uint64) {
	s.appSeq = seq
	s.app = layer
	if s.switchSeq >= seq {
		s.app = ""
	}
}

// switchTo changes the base layer. It overrides an application layer only if that
// layer was already selected at seq, when the key was pressed.
func (s *layerStack) switchTo(layer string, seq uint64) {
	s.base = layer
	s.switchSeq = max(s.switchSeq, seq)
	if seq >= s.appSeq {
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
