package klipper

import (
	"errors"
	"fmt"
)

var (
	// ErrTimeout indicates an operation timed out waiting for MCU ACK or response.
	ErrTimeout = errors.New("klipper: timeout")
	// ErrClosed indicates the MCU connection or transport has been closed.
	ErrClosed = errors.New("klipper: connection closed")
	// ErrSyncFailed indicates initial serial sequence synchronization with the MCU failed.
	ErrSyncFailed = errors.New("klipper: sequence synchronization failed")
	// ErrShutdown indicates the MCU is in shutdown state.
	ErrShutdown = errors.New("klipper: MCU is shutdown")
	// ErrUnknownCommand indicates the requested command does not exist in the MCU dictionary.
	ErrUnknownCommand = errors.New("klipper: unknown command")
	// ErrUnknownResponse indicates the requested response does not exist in the MCU dictionary.
	ErrUnknownResponse = errors.New("klipper: unknown response")
	// ErrUnknownPin indicates a pin name is not present in the MCU pin enumeration.
	ErrUnknownPin = errors.New("klipper: unknown pin")
	// ErrUnknownEnum indicates an enumeration or enumeration value was not found.
	ErrUnknownEnum = errors.New("klipper: unknown enumeration value")
	// ErrInvalidParam indicates a missing or invalid command parameter.
	ErrInvalidParam = errors.New("klipper: invalid parameter")
	// ErrMessageTooLarge indicates an encoded command exceeds the 59-byte frame payload limit.
	ErrMessageTooLarge = errors.New("klipper: message exceeds max payload size")
	// ErrAlreadyConfigured indicates the MCU configuration is already finalized.
	ErrAlreadyConfigured = errors.New("klipper: MCU already configured")
	// ErrNotConfigured indicates an operation requires a finalized MCU configuration.
	ErrNotConfigured = errors.New("klipper: MCU not configured")
	// ErrUnsupported indicates the connected MCU firmware does not support this feature.
	ErrUnsupported = errors.New("klipper: unsupported by MCU firmware")
	// ErrNoMCUFound indicates no Klipper MCU was detected during port discovery.
	ErrNoMCUFound = errors.New("klipper: no MCU found")
)

// ShutdownError wraps an MCU shutdown event as a Go error.
type ShutdownError struct {
	Clock          uint32
	StaticStringID uint16
	Reason         string
}

func (e *ShutdownError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("klipper: MCU shutdown (clock=%d, id=%d): %s", e.Clock, e.StaticStringID, e.Reason)
	}
	return fmt.Sprintf("klipper: MCU shutdown (clock=%d, id=%d)", e.Clock, e.StaticStringID)
}

func (e *ShutdownError) Is(target error) bool {
	return target == ErrShutdown
}
