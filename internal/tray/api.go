package tray

import (
	"github.com/zakuro9715/DvorakZ/keyboard"
)

// Start runs the notification area icon and menu.
func Start(simulated *keyboard.SimulatedKeyboard) func() {
	return startNativeTray(simulated)
}
