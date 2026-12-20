//go:build !linux && !windows

package tools

import (
	"context"
	"fmt"
)

type unsupportedComputerBackend struct{}

func newComputerBackend() (computerBackend, error) {
	return unsupportedComputerBackend{}, nil
}

func (unsupportedComputerBackend) err() error {
	return fmt.Errorf("computer control is not supported on this OS in this build (Linux and Windows only)")
}

func (unsupportedComputerBackend) Screenshot(context.Context) ([]byte, error) {
	return nil, unsupportedComputerBackend{}.err()
}
func (unsupportedComputerBackend) Move(context.Context, int, int) error {
	return unsupportedComputerBackend{}.err()
}
func (unsupportedComputerBackend) Click(context.Context, int, int, string, bool) error {
	return unsupportedComputerBackend{}.err()
}
func (unsupportedComputerBackend) Type(context.Context, string) error {
	return unsupportedComputerBackend{}.err()
}
func (unsupportedComputerBackend) Key(context.Context, string) error {
	return unsupportedComputerBackend{}.err()
}
func (unsupportedComputerBackend) Scroll(context.Context, int, int) error {
	return unsupportedComputerBackend{}.err()
}
func (unsupportedComputerBackend) Windows(context.Context) ([]string, error) {
	return nil, unsupportedComputerBackend{}.err()
}
