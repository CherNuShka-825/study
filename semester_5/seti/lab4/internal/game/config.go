package game

import (
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

const (
	MinSize       = 10
	MaxSize       = 100
	MinPlayers    = 1
	MaxPlayers    = 6
	MaxSnakes     = 4
	MinLength     = 2
	MaxLength     = 32
	MinFood       = 0
	MaxFood       = 10
	MaxPlayerName = 24
	MaxGameName   = 32
	MinDelay      = 100 * time.Millisecond
	MaxDelay      = 3000 * time.Millisecond
	SpawnRadius   = 2
)

type Config struct {
	Width, Height, Food int
	Delay               time.Duration
}

func DefaultConfig() Config {
	return Config{Width: 40, Height: 30, Food: 1, Delay: time.Second}
}

func ValidateRange(field string, value, low, high int) error {
	if value < low || value > high {
		return fmt.Errorf("%s must be between %d and %d (got %d)", field, low, high, value)
	}
	return nil
}

func (c Config) Validate() error {
	err := errors.Join(ValidateRange("width", c.Width, MinSize, MaxSize), ValidateRange("height", c.Height, MinSize, MaxSize), ValidateRange("static food", c.Food, MinFood, MaxFood))
	if c.Delay < MinDelay || c.Delay > MaxDelay || c.Delay%time.Millisecond != 0 {
		err = errors.Join(err, fmt.Errorf("tick interval must be an integer between %d and %d ms (got %s)", MinDelay.Milliseconds(), MaxDelay.Milliseconds(), c.Delay))
	}
	return err
}

func ValidateName(name, field string, limit int) error {
	if name == "" {
		return fmt.Errorf("%s cannot be empty", field)
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("%s must be valid UTF-8", field)
	}
	if len(name) > limit {
		return fmt.Errorf("%s must not exceed %d UTF-8 bytes (got %d)", field, limit, len(name))
	}
	return nil
}

func mod(x, n int) int { return (x%n + n) % n }

func (c Config) Wrap(p Point) Point { return Point{mod(p.X, c.Width), mod(p.Y, c.Height)} }

func (c Config) Contains(p Point) bool {
	return p.X >= 0 && p.X < c.Width && p.Y >= 0 && p.Y < c.Height
}
