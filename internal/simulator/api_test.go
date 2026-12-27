package simulator_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

func TestNewSessionWithClockAndUpdateCallback(t *testing.T) {
	now := time.Unix(0, 0)
	var fire func()
	var updates []simulator.Update
	var session *simulator.Session
	session = simulator.NewSession(
		simulator.WithClock(func() time.Time { return now }, func(delay time.Duration, fn func()) func() {
			fire = func() {
				now = now.Add(delay)
				fn()
			}
			return func() {}
		}),
		simulator.WithOnUpdate(func() { updates = append(updates, session.Drain()) }),
	)

	result := session.LoadConfig(`
[global.remaps]
a = ["10ms", "exit"]
`)
	require.True(t, result.OK, result.Error)
	_, err := session.HandleKey("a", keyboard.Press)
	require.NoError(t, err)
	require.NotNil(t, fire)
	require.Empty(t, updates)

	fire()
	require.Len(t, updates, 1)
	require.True(t, updates[0].State.Exited)
}
