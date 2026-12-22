package keyboard

import (
	"github.com/zakuro9715/DvorakZ/config"
)

// NewSimulatedKeyboard creates a remapping engine.
func NewSimulatedKeyboard(cfg config.Config, output Output) *SimulatedKeyboard {
	return newSimulatedKeyboard(cfg, output)
}
