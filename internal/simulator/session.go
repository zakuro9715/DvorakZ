// Package simulator provides a platform-independent simulation session around keyboard.SimulatedKeyboard.
package simulator

import (
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/config/parser"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

// EventSource identifies where a logged simulator event originated.
type EventSource string

// EventSource values classify logged simulator events.
const (
	SourceInput       EventSource = "input"
	SourceSynthetic   EventSource = "synthetic"
	SourcePassthrough EventSource = "passthrough"
	SourceControl     EventSource = "control"
)

const (
	eventKindPress     = "press"
	eventKindRelease   = "release"
	eventKindText      = "text"
	eventKindExit      = "exit"
	eventKindError     = "error"
	eventKindClipboard = "clipboard"

	dispositionConsume     = "consume"
	dispositionPassthrough = "passthrough"
)

// LogEvent represents one input, output, or control event recorded by the simulator.
type LogEvent struct {
	Seq         uint64      `json:"seq"`
	Source      EventSource `json:"source"`
	Key         string      `json:"key,omitempty"`
	Kind        string      `json:"kind"`
	Text        string      `json:"text,omitempty"`
	Disposition string      `json:"disposition,omitempty"`
	Repeat      bool        `json:"repeat,omitempty"`
	Message     string      `json:"message,omitempty"`
}

// StateSnapshot is the JSON-serializable view of keyboard engine state.
type StateSnapshot struct {
	DefaultLayer    string   `json:"defaultLayer"`
	BaseLayer       string   `json:"baseLayer"`
	ActiveLayer     string   `json:"activeLayer"`
	ToggledLayers   []string `json:"toggledLayers"`
	Layers          []string `json:"layers"`
	Paused          bool     `json:"paused"`
	Exited          bool     `json:"exited"`
	ActiveModifiers []string `json:"activeModifiers"`
}

// Update carries the latest engine state, previews, pressed keys, and newly emitted events.
type Update struct {
	State           StateSnapshot          `json:"state"`
	Bindings        map[string]BindingInfo `json:"bindings"`
	PhysicalPressed []string               `json:"physicalPressed"`
	OutputPressed   []string               `json:"outputPressed"`
	Events          []LogEvent             `json:"events"`
}

// ConfigResult reports the outcome of loading configuration text.
type ConfigResult struct {
	OK          bool         `json:"ok"`
	Error       string       `json:"error,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
	Update      *Update      `json:"update,omitempty"`
}

// Option configures a Session.
type Option func(*Session)

func withClock(now func() time.Time, after func(time.Duration, func()) func()) Option {
	return func(s *Session) {
		if now != nil {
			s.nowFunc = now
		}
		if after != nil {
			s.afterFunc = after
		}
	}
}

func withOnUpdate(fn func()) Option {
	return func(s *Session) {
		s.onUpdate = fn
	}
}

// Session manages a SimulatedKeyboard instance, key state tracking, and event logging.
// s.mu is strictly a leaf lock: Session never calls SimulatedKeyboard methods while holding s.mu.
type Session struct {
	mu              sync.Mutex
	cfg             config.Config
	kb              *keyboard.SimulatedKeyboard
	nowFunc         func() time.Time
	afterFunc       func(time.Duration, func()) func()
	timerStop       func()
	timerSeq        uint64
	timerSyncGen    uint64
	onUpdate        func()
	previewKeys     []previewTarget
	physicalPressed map[keys.Key]bool
	outputPressed   map[keys.Key]bool
	pendingEvents   []LogEvent
	seq             uint64
	exitRecorded    bool
}

type previewTarget struct {
	name string
	key  keys.Key
}

type sessionOutput struct {
	session *Session
	owner   *keyboard.SimulatedKeyboard
	sendErr error
}

func (o *sessionOutput) Send(event keyboard.Event) error {
	if o.sendErr != nil {
		return o.sendErr
	}
	o.session.recordSynthetic(o.owner, event)
	return nil
}

type sessionClipboard struct {
	session *Session
	owner   *keyboard.SimulatedKeyboard
	items   []keyboard.ClipboardItem
}

func (c *sessionClipboard) Read() ([]keyboard.ClipboardItem, error) {
	return c.items, nil
}

func (c *sessionClipboard) Write(items []keyboard.ClipboardItem) error {
	c.items = items
	c.session.recordClipboard(c.owner, "clipboard: "+strconv.Quote(string(items[0].Data)))
	return nil
}

func (c *sessionClipboard) EncodeText(text string) []keyboard.ClipboardItem {
	return []keyboard.ClipboardItem{{Data: []byte(text)}}
}

// Sequence is constant because nothing else changes the clipboard.
func (c *sessionClipboard) Sequence() uint32 { return 0 }

func (c *sessionClipboard) Clear() error {
	c.items = nil
	c.session.recordClipboard(c.owner, "clipboard-clear")
	return nil
}

func defaultAfterFunc(d time.Duration, f func()) func() {
	t := time.AfterFunc(d, f)
	return func() { t.Stop() }
}

func newSession(opts ...Option) *Session {
	s := &Session{
		nowFunc:         time.Now,
		afterFunc:       defaultAfterFunc,
		physicalPressed: make(map[keys.Key]bool),
		outputPressed:   make(map[keys.Key]bool),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	s.kb = s.newKeyboard(config.Config{})
	return s
}

func (s *Session) newKeyboard(cfg config.Config) *keyboard.SimulatedKeyboard {
	out := &sessionOutput{session: s}
	return s.newKeyboardWithOutput(cfg, out)
}

func (s *Session) newKeyboardWithOutput(cfg config.Config, out *sessionOutput) *keyboard.SimulatedKeyboard {
	clip := &sessionClipboard{session: s}
	kb := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.WithClipboard(clip))
	out.owner = kb
	clip.owner = kb
	return kb
}

// SetOnUpdate replaces the callback invoked when asynchronous delayed actions complete.
// The callback should make the caller fetch the result with Drain.
func (s *Session) SetOnUpdate(fn func()) {
	s.mu.Lock()
	s.onUpdate = fn
	s.mu.Unlock()
}

// SetPreviewKeys configures the list of canonical key names included in Update.Bindings.
func (s *Session) SetPreviewKeys(names []string) Update {
	targets := make([]previewTarget, 0, len(names))
	for _, name := range names {
		if key, ok := keys.Lookup(name); ok {
			targets = append(targets, previewTarget{name: name, key: key})
		}
	}
	s.mu.Lock()
	s.previewKeys = targets
	kb := s.kb
	s.mu.Unlock()
	return s.drainUpdate(kb)
}

// LoadConfig parses and validates TOML configuration text and applies it to the engine.
func (s *Session) LoadConfig(source string) ConfigResult {
	return s.LoadConfigWithPath("config.toml", source)
}

// LoadConfigWithPath parses and validates configuration text using path for its format, relative includes, and diagnostics.
func (s *Session) LoadConfigWithPath(path, source string) ConfigResult {
	return s.LoadConfigAs(path, formats.Auto, source)
}

// LoadConfigAs is like LoadConfigWithPath, but parses source as format regardless of the extension of path.
// An empty path selects the default file name for format.
func (s *Session) LoadConfigAs(path string, format formats.Format, source string) ConfigResult {
	if path == "" {
		path = DefaultConfigName(format)
	}
	cfg, err := parser.ParseFileAs(path, []byte(source), format)
	if err != nil {
		msg, diags := formatConfigError(err)
		return ConfigResult{
			OK:          false,
			Error:       msg,
			Diagnostics: diags,
		}
	}

	s.mu.Lock()
	s.cfg = cfg
	kb := s.kb
	s.mu.Unlock()

	if kb.State().Exited {
		kb = s.replaceKeyboard(cfg)
	} else {
		kb.ReplaceConfig(cfg)
		s.syncTimer(kb)
	}

	update := s.drainUpdate(kb)
	return ConfigResult{OK: true, Update: &update}
}

// HandleKey processes a physical press or release event for keyName and returns the updated state.
func (s *Session) HandleKey(keyName string, kind keyboard.EventKind) (Update, error) {
	key, ok := keys.Lookup(keyName)
	if !ok {
		return Update{}, fmt.Errorf("unknown key %q", keyName)
	}
	canonical := keys.Name(key)
	kindStr := eventKindString(kind)

	s.mu.Lock()
	kb := s.kb
	nowFn := s.nowFunc
	repeat := kind == keyboard.Press && s.physicalPressed[key]
	if kind == keyboard.Press {
		s.physicalPressed[key] = true
	} else {
		delete(s.physicalPressed, key)
	}
	s.seq++
	inputSeq := s.seq
	inputIndex := len(s.pendingEvents)
	s.pendingEvents = append(s.pendingEvents, LogEvent{
		Seq:    inputSeq,
		Source: SourceInput,
		Key:    canonical,
		Kind:   kindStr,
		Repeat: repeat,
	})
	s.mu.Unlock()

	disp, err := kb.Handle(keyboard.Event{Key: key, Kind: kind}, nowFn())

	s.mu.Lock()
	if s.kb == kb && inputIndex < len(s.pendingEvents) && s.pendingEvents[inputIndex].Seq == inputSeq {
		s.pendingEvents[inputIndex].Disposition = dispositionString(disp)
	}
	if s.kb == kb {
		if err != nil {
			s.appendEventLocked(LogEvent{
				Source:  SourceControl,
				Kind:    eventKindError,
				Message: err.Error(),
			})
		}
		if disp == keyboard.PassThrough {
			applyKeyTransition(s.outputPressed, key, kind)
			s.appendEventLocked(LogEvent{
				Source: SourcePassthrough,
				Key:    canonical,
				Kind:   kindStr,
			})
		}
	}
	s.mu.Unlock()

	s.handleExitIfNeeded(kb)
	s.syncTimer(kb)
	return s.drainUpdate(kb), nil
}

// ReleaseAll releases all held synthetic keys and clears physical press tracking.
func (s *Session) ReleaseAll() Update {
	s.mu.Lock()
	kb := s.kb
	s.mu.Unlock()

	err := kb.ReleaseAll()

	s.mu.Lock()
	if s.kb == kb {
		clear(s.physicalPressed)
		clear(s.outputPressed)
		if err != nil {
			s.appendEventLocked(LogEvent{
				Source:  SourceControl,
				Kind:    eventKindError,
				Message: err.Error(),
			})
		}
	}
	s.mu.Unlock()
	s.syncTimer(kb)
	return s.drainUpdate(kb)
}

// Reset creates a fresh keyboard engine using the current active configuration.
func (s *Session) Reset() Update {
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()

	kb := s.replaceKeyboard(cfg)
	return s.drainUpdate(kb)
}

// Snapshot returns the current simulator state and binding previews without draining events.
func (s *Session) Snapshot() Update {
	s.mu.Lock()
	kb := s.kb
	s.mu.Unlock()
	return s.buildUpdate(kb, false)
}

// Drain returns the current simulator state with the events that no update has returned yet.
func (s *Session) Drain() Update {
	s.mu.Lock()
	kb := s.kb
	s.mu.Unlock()
	return s.drainUpdate(kb)
}

func (s *Session) replaceKeyboard(cfg config.Config) *keyboard.SimulatedKeyboard {
	s.mu.Lock()
	old := s.kb
	if s.timerStop != nil {
		s.timerStop()
		s.timerStop = nil
	}
	s.timerSeq++
	s.timerSyncGen++
	s.mu.Unlock()

	if old != nil {
		_ = old.ReleaseAll()
	}

	next := s.newKeyboard(cfg)

	s.mu.Lock()
	s.kb = next
	clear(s.physicalPressed)
	clear(s.outputPressed)
	s.pendingEvents = nil
	s.exitRecorded = false
	s.mu.Unlock()
	return next
}

func (s *Session) recordSynthetic(origin *keyboard.SimulatedKeyboard, event keyboard.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kb != origin {
		return
	}
	if event.Text != "" {
		s.appendEventLocked(LogEvent{Source: SourceSynthetic, Kind: eventKindText, Text: event.Text})
		return
	}
	name := keys.Name(event.Key)
	if event.Delta != 0 {
		name = formatWheel(event.Key, event.Delta)
	}
	applyKeyTransition(s.outputPressed, event.Key, event.Kind)
	s.appendEventLocked(LogEvent{
		Source: SourceSynthetic,
		Key:    name,
		Kind:   eventKindString(event.Kind),
	})
}

func (s *Session) recordClipboard(origin *keyboard.SimulatedKeyboard, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kb != origin {
		return
	}
	s.appendEventLocked(LogEvent{
		Source:  SourceControl,
		Kind:    eventKindClipboard,
		Message: message,
	})
}

func (s *Session) syncTimer(kb *keyboard.SimulatedKeyboard) {
	s.mu.Lock()
	if s.kb != kb {
		s.mu.Unlock()
		return
	}
	s.timerSyncGen++
	gen := s.timerSyncGen
	s.mu.Unlock()

	deadline, ok := kb.NextDeadline()
	s.applyTimerSnapshot(kb, gen, deadline, ok)
}

func (s *Session) applyTimerSnapshot(kb *keyboard.SimulatedKeyboard, gen uint64, deadline time.Time, ok bool) {
	s.mu.Lock()
	if s.kb != kb || s.timerSyncGen != gen {
		s.mu.Unlock()
		return
	}
	if s.timerStop != nil {
		s.timerStop()
		s.timerStop = nil
	}
	s.timerSeq++
	if !ok {
		s.mu.Unlock()
		return
	}
	seq := s.timerSeq
	delay := max(0, deadline.Sub(s.nowFunc()))
	after := s.afterFunc
	s.mu.Unlock()

	stop := after(delay, func() {
		s.onTimer(kb, deadline, seq)
	})

	s.mu.Lock()
	if s.kb == kb && s.timerSeq == seq {
		s.timerStop = stop
	} else if stop != nil {
		stop()
	}
	s.mu.Unlock()
}

func (s *Session) onTimer(origin *keyboard.SimulatedKeyboard, deadline time.Time, seq uint64) {
	s.mu.Lock()
	active := s.kb == origin && s.timerSeq == seq
	nowFn := s.nowFunc
	s.mu.Unlock()
	if !active {
		return
	}

	now := nowFn()
	if now.Before(deadline) {
		now = deadline
	}
	if err := origin.Tick(now); err != nil {
		s.mu.Lock()
		if s.kb == origin {
			s.appendEventLocked(LogEvent{
				Source:  SourceControl,
				Kind:    eventKindError,
				Message: err.Error(),
			})
		}
		s.mu.Unlock()
	}

	s.handleExitIfNeeded(origin)
	s.syncTimer(origin)

	// Events stay pending so that they keep their order with later input.
	s.mu.Lock()
	cb := s.onUpdate
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func (s *Session) handleExitIfNeeded(kb *keyboard.SimulatedKeyboard) {
	select {
	case <-kb.ExitRequested():
	default:
		return
	}

	s.mu.Lock()
	if s.kb != kb || s.exitRecorded {
		s.mu.Unlock()
		return
	}
	s.exitRecorded = true
	s.mu.Unlock()

	err := kb.ReleaseAll()

	s.mu.Lock()
	if s.kb == kb {
		clear(s.physicalPressed)
		clear(s.outputPressed)
		if err != nil {
			s.appendEventLocked(LogEvent{
				Source:  SourceControl,
				Kind:    eventKindError,
				Message: err.Error(),
			})
		}
		s.appendEventLocked(LogEvent{
			Source: SourceControl,
			Kind:   eventKindExit,
		})
	}
	s.mu.Unlock()
}

func (s *Session) drainUpdate(kb *keyboard.SimulatedKeyboard) Update {
	return s.buildUpdate(kb, true)
}

func (s *Session) buildUpdate(kb *keyboard.SimulatedKeyboard, drain bool) Update {
	state := kb.State()

	s.mu.Lock()
	targets := slices.Clone(s.previewKeys)
	s.mu.Unlock()

	bindings := make(map[string]BindingInfo, len(targets))
	for _, target := range targets {
		bindings[target.name] = formatBindingPreview(kb.Preview(target.key))
	}

	s.mu.Lock()
	physical := sortedKeyNames(s.physicalPressed)
	output := sortedKeyNames(s.outputPressed)
	var events []LogEvent
	if drain && len(s.pendingEvents) > 0 {
		events = s.pendingEvents
		s.pendingEvents = nil
	} else {
		events = []LogEvent{}
	}
	s.mu.Unlock()

	return Update{
		State:           toStateSnapshot(state),
		Bindings:        bindings,
		PhysicalPressed: physical,
		OutputPressed:   output,
		Events:          events,
	}
}

func (s *Session) appendEventLocked(ev LogEvent) {
	s.seq++
	ev.Seq = s.seq
	s.pendingEvents = append(s.pendingEvents, ev)
}

func toStateSnapshot(st keyboard.State) StateSnapshot {
	toggled := st.ToggledLayers
	if toggled == nil {
		toggled = []string{}
	}
	layers := st.Layers
	if layers == nil {
		layers = []string{}
	}
	modKeys := st.ActiveModifiers.Keys()
	mods := make([]string, len(modKeys))
	for i, key := range modKeys {
		mods[i] = keys.Name(key)
	}
	return StateSnapshot{
		DefaultLayer:    st.DefaultLayer,
		BaseLayer:       st.BaseLayer,
		ActiveLayer:     st.ActiveLayer,
		ToggledLayers:   toggled,
		Layers:          layers,
		Paused:          st.Paused,
		Exited:          st.Exited,
		ActiveModifiers: mods,
	}
}

func sortedKeyNames(pressed map[keys.Key]bool) []string {
	names := make([]string, 0, len(pressed))
	for key, down := range pressed {
		if down {
			names = append(names, keys.Name(key))
		}
	}
	slices.Sort(names)
	return names
}

func applyKeyTransition(pressed map[keys.Key]bool, key keys.Key, kind keyboard.EventKind) {
	// Wheel keys scroll once and have no held state.
	if keys.IsWheel(key) {
		return
	}
	if kind == keyboard.Press {
		pressed[key] = true
		return
	}
	delete(pressed, key)
}

func eventKindString(kind keyboard.EventKind) string {
	if kind == keyboard.Press {
		return eventKindPress
	}
	return eventKindRelease
}

func dispositionString(disp keyboard.Disposition) string {
	if disp == keyboard.Consume {
		return dispositionConsume
	}
	return dispositionPassthrough
}
