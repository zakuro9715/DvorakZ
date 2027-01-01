package tests

import (
	"io/fs"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

var simTokenPattern = regexp.MustCompile(`#.*|clip:"(?:\\.|[^"\\\n])*"?[^\s#]*|[^\s#]+`)

type simTimer struct {
	seq      uint64
	deadline time.Time
	fn       func()
	canceled bool
}

type simClock struct {
	mu     sync.Mutex
	now    time.Time
	seq    uint64
	timers []*simTimer
}

func (c *simClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *simClock) After(d time.Duration, fn func()) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	timer := &simTimer{
		seq:      c.seq,
		deadline: c.now.Add(d),
		fn:       fn,
	}
	c.timers = append(c.timers, timer)
	return func() {
		c.mu.Lock()
		timer.canceled = true
		c.mu.Unlock()
	}
}

func (c *simClock) Advance(d time.Duration) {
	c.mu.Lock()
	target := c.now.Add(d)
	for {
		var next *simTimer
		for _, timer := range c.timers {
			if timer.canceled || timer.deadline.After(target) {
				continue
			}
			if next == nil || timer.deadline.Before(next.deadline) || (timer.deadline.Equal(next.deadline) && timer.seq < next.seq) {
				next = timer
			}
		}
		if next == nil {
			c.now = target
			c.mu.Unlock()
			return
		}
		next.canceled = true
		c.now = next.deadline
		c.mu.Unlock()
		next.fn()
		c.mu.Lock()
	}
}

type simFixture struct {
	path   string
	config string
	hasEnv bool
	input  string
	output string
}

type simInputStep struct {
	wait   time.Duration
	events []simKeyStep
}

type simKeyStep struct {
	key  string
	kind keyboard.EventKind
}

func TestSimulatorMatchesBehaviorFixtures(t *testing.T) {
	dirs := []string{
		"actions",
		"clipboard",
		"control",
		"definitions",
		"delay",
		"key-output",
		"layers",
		"layouts",
		"modifiers",
		"mouse",
		"multi-tap",
		"multi-tap/exit",
		"remaps",
		"tap-dance",
		"unicode",
	}

	var loaded []simFixture
	for _, dir := range dirs {
		entries, err := fs.ReadDir(fixtures, dir)
		require.NoError(t, err)
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			ext := path.Ext(entry.Name())
			if ext != ".toml" && ext != ".dvk" {
				continue
			}
			fixturePath := path.Join(dir, entry.Name())
			data, err := fs.ReadFile(fixtures, fixturePath)
			require.NoError(t, err)
			cfgText, hasEnv, inText, outText := parseSimFixture(string(data), ext)
			loaded = append(loaded, simFixture{
				path:   fixturePath,
				config: cfgText,
				hasEnv: hasEnv,
				input:  inText,
				output: outText,
			})
		}
	}

	ranCount := 0
	for _, f := range loaded {
		t.Run(f.path, func(t *testing.T) {
			if f.hasEnv {
				t.Skip("simulator session does not inject fixture Env")
			}
			inputSteps, skipReason := parseSimInput(t, f.input)
			if skipReason != "" {
				t.Skip(skipReason)
			}
			wantTokens, skipReason := parseSimOutput(t, f.output)
			if skipReason != "" {
				t.Skip(skipReason)
			}

			ranCount++
			gotTokens := runSimulatorFixture(t, f.path, f.config, inputSteps)
			assert.Equal(t, wantTokens, gotTokens)
		})
	}
	assert.Greater(t, ranCount, 100)
}

func runSimulatorFixture(t *testing.T, fixturePath, configText string, inputSteps []simInputStep) []string {
	t.Helper()

	clock := &simClock{now: time.Unix(0, 0)}
	sess := simulator.NewSession(simulator.WithClock(clock.Now, clock.After))

	var gotTokens []string
	exited := false
	collect := func(u simulator.Update) {
		exitIdx := -1
		for _, ev := range u.Events {
			switch ev.Source {
			case simulator.SourceSynthetic, simulator.SourcePassthrough:
				gotTokens = append(gotTokens, formatSessionOutputEvent(t, ev))
			case simulator.SourceControl:
				switch ev.Kind {
				case "clipboard":
					gotTokens = append(gotTokens, formatSessionClipboardEvent(t, ev.Message))
				case "exit":
					exitIdx = len(gotTokens)
					exited = true
				}
			case simulator.SourceInput:
			}
		}
		if exitIdx >= 0 {
			sortTrailingReleases(gotTokens[:exitIdx])
			gotTokens = append(gotTokens, "exit")
		}
	}
	sess.SetOnUpdate(func() {
		collect(sess.Drain())
	})

	res := sess.LoadConfigWithPath(fixturePath, configText)
	require.True(t, res.OK, res.Error)
	if res.Update != nil {
		collect(*res.Update)
	}

	for _, step := range inputSteps {
		if exited {
			break
		}
		if step.wait > 0 {
			clock.Advance(step.wait)
			continue
		}
		for _, ev := range step.events {
			if exited {
				break
			}
			u, err := sess.HandleKey(ev.key, ev.kind)
			require.NoError(t, err)
			collect(u)
		}
	}

	return gotTokens
}

func formatSessionOutputEvent(t *testing.T, ev simulator.LogEvent) string {
	t.Helper()
	if ev.Kind == "text" {
		return "unicode:" + ev.Text
	}
	if keyName, notchesStr, isWheel := strings.Cut(ev.Key, " "); isWheel {
		notches, err := strconv.ParseFloat(notchesStr, 64)
		require.NoError(t, err)
		delta := int32(math.Round(notches * float64(config.DefaultWheelDelta)))
		return keyName + ":" + strconv.FormatInt(int64(delta), 10)
	}
	if ev.Kind == "press" {
		return ev.Key + ":down"
	}
	return ev.Key + ":up"
}

func formatSessionClipboardEvent(t *testing.T, msg string) string {
	t.Helper()
	if msg == "clipboard-clear" {
		return "clip:clear"
	}
	quoted, ok := strings.CutPrefix(msg, "clipboard: ")
	require.True(t, ok, "unexpected clipboard message %q", msg)
	return "clip:" + quoted
}

func sortTrailingReleases(tokens []string) {
	start := len(tokens)
	for start > 0 && strings.HasSuffix(tokens[start-1], ":up") {
		start--
	}
	slices.Sort(tokens[start:])
}

func parseSimFixture(text, extension string) (configText string, hasEnv bool, inputText, outputText string) {
	prefix := "# "
	if extension == ".dvk" {
		prefix = "// "
	}
	envMarker := prefix + "Env:"
	inputMarker := prefix + "Input:"
	outputMarker := prefix + "Output:"

	var cfgBuf, inBuf, outBuf strings.Builder
	section := 0
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		switch line {
		case envMarker:
			hasEnv = true
			section = 1
			continue
		case inputMarker:
			section = 2
			continue
		case outputMarker:
			section = 3
			continue
		}
		if section >= 2 && strings.TrimSpace(line) != "" {
			line = strings.TrimPrefix(line, prefix)
		}
		switch section {
		case 0:
			cfgBuf.WriteString(line)
			cfgBuf.WriteByte('\n')
		case 2:
			inBuf.WriteString(line)
			inBuf.WriteByte('\n')
		case 3:
			outBuf.WriteString(line)
			outBuf.WriteByte('\n')
		}
	}
	return cfgBuf.String(), hasEnv, inBuf.String(), outBuf.String()
}

func tokenizeSimDSL(text string) []string {
	var out []string
	for _, match := range simTokenPattern.FindAllString(text, -1) {
		if !strings.HasPrefix(match, "#") {
			out = append(out, match)
		}
	}
	return out
}

func parseSimInput(t *testing.T, text string) ([]simInputStep, string) {
	t.Helper()
	var steps []simInputStep
	for _, token := range tokenizeSimDSL(text) {
		if strings.HasPrefix(token, "focus:") {
			return nil, "simulator does not simulate focus events"
		}
		if strings.HasPrefix(token, "clip:") {
			return nil, "simulator session does not pre-populate clipboard input"
		}
		if wait, ok := parseSimDuration(token); ok {
			steps = append(steps, simInputStep{wait: wait})
			continue
		}
		events, skipReason := expandKeyToken(t, token)
		if skipReason != "" {
			return nil, skipReason
		}
		steps = append(steps, simInputStep{events: events})
	}
	return steps, ""
}

func parseSimOutput(t *testing.T, text string) ([]string, string) {
	t.Helper()
	var out []string
	for _, token := range tokenizeSimDSL(text) {
		if token == "exit" {
			out = append(out, token)
			continue
		}
		if strings.HasPrefix(token, "unicode:") {
			out = append(out, token)
			continue
		}
		if rest, ok := strings.CutPrefix(token, "clip:"); ok {
			if rest == "clear" {
				out = append(out, "clip:clear")
				continue
			}
			unquoted, err := strconv.Unquote(rest)
			require.NoError(t, err, token)
			out = append(out, "clip:"+strconv.Quote(unquoted))
			continue
		}
		name, action, hasAction := strings.Cut(token, ":")
		if hasAction && action != "down" && action != "up" {
			if _, err := strconv.ParseInt(action, 10, 32); err == nil {
				canonical, skipReason := canonicalKeyName(t, name)
				if skipReason != "" {
					return nil, skipReason
				}
				out = append(out, canonical+":"+action)
				continue
			}
		}
		events, skipReason := expandKeyToken(t, token)
		if skipReason != "" {
			return nil, skipReason
		}
		for _, ev := range events {
			suffix := ":down"
			if ev.kind == keyboard.Release {
				suffix = ":up"
			}
			out = append(out, ev.key+suffix)
		}
	}
	return out, ""
}

func expandKeyToken(t *testing.T, token string) ([]simKeyStep, string) {
	t.Helper()
	name, action, hasAction := strings.Cut(token, ":")
	var mods []string
	for {
		prefix, rest, found := strings.Cut(name, "-")
		if !found {
			break
		}
		var modName string
		switch prefix {
		case "C":
			modName = "ctrl"
		case "S":
			modName = "shift"
		case "M":
			modName = "alt"
		}
		if modName == "" {
			break
		}
		mods = append(mods, modName)
		name = rest
	}
	canonical, skipReason := canonicalKeyName(t, name)
	if skipReason != "" {
		return nil, skipReason
	}
	if !hasAction {
		events := make([]simKeyStep, 0, len(mods)*2+2)
		for _, m := range mods {
			events = append(events, simKeyStep{key: m, kind: keyboard.Press})
		}
		events = append(events,
			simKeyStep{key: canonical, kind: keyboard.Press},
			simKeyStep{key: canonical, kind: keyboard.Release},
		)
		for _, m := range slices.Backward(mods) {
			events = append(events, simKeyStep{key: m, kind: keyboard.Release})
		}
		return events, ""
	}
	if action == "down" {
		return []simKeyStep{{key: canonical, kind: keyboard.Press}}, ""
	}
	require.Equal(t, "up", action, token)
	return []simKeyStep{{key: canonical, kind: keyboard.Release}}, ""
}

func canonicalKeyName(t *testing.T, name string) (string, string) {
	t.Helper()
	if len(name) > 2 && name[0] == '0' && (name[1] == 'x' || name[1] == 'X') {
		return "", "simulator HandleKey requires named keys rather than raw scan codes"
	}
	k, ok := keys.Lookup(name)
	require.True(t, ok, "unknown key %q", name)
	return keys.Name(k), ""
}

func parseSimDuration(token string) (time.Duration, bool) {
	if len(token) < 2 {
		return 0, false
	}
	last := token[len(token)-1]
	if last != 's' && last != 'm' && last != 'h' {
		return 0, false
	}
	if token[0] < '0' || token[0] > '9' {
		return 0, false
	}
	d, err := time.ParseDuration(token)
	return d, err == nil && d > 0
}
