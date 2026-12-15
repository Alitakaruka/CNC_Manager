package klipper

import (
	"context"
	"fmt"
	"hash/crc32"
)

// ConfigBuilder collects MCU peripheral configurations, automatically allocates
// unique OIDs, computes a deterministic CRC32, and atomically applies the
// allocate_oids -> config_* -> finalize_config sequence.
type ConfigBuilder struct {
	mcu      *MCU
	nextOID  int
	commands []CommandCall
	applied  bool
}

func newConfigBuilder(mcu *MCU) *ConfigBuilder {
	return &ConfigBuilder{mcu: mcu}
}

// MCU returns the underlying MCU associated with this builder.
func (cb *ConfigBuilder) MCU() *MCU {
	return cb.mcu
}

// AllocOID allocates and returns the next sequential object ID (0..255).
func (cb *ConfigBuilder) AllocOID() (uint8, error) {
	if cb.applied {
		return 0, fmt.Errorf("%w: config builder already applied", ErrAlreadyConfigured)
	}
	if cb.nextOID >= 256 {
		return 0, fmt.Errorf("%w: exceeded maximum 256 OIDs", ErrInvalidParam)
	}
	oid := uint8(cb.nextOID)
	cb.nextOID++
	return oid, nil
}

// OIDCount returns the number of OIDs allocated so far.
func (cb *ConfigBuilder) OIDCount() uint8 {
	return uint8(cb.nextOID)
}

// AddCommand appends a raw configuration command to be sent before finalize_config.
func (cb *ConfigBuilder) AddCommand(name string, params Params) error {
	if cb.applied {
		return fmt.Errorf("%w: config builder already applied", ErrAlreadyConfigured)
	}
	if !cb.mcu.HasCommand(name) {
		return fmt.Errorf("%w: %s", ErrUnsupported, name)
	}
	// Validate encoding eagerly so mistakes are caught before Apply.
	if _, err := cb.mcu.Dictionary().EncodeCommand(name, params); err != nil {
		return err
	}
	cb.commands = append(cb.commands, CommandCall{Name: name, Params: params})
	return nil
}

// CRC computes a deterministic IEEE CRC32 over the serialized configuration commands.
func (cb *ConfigBuilder) CRC() (uint32, error) {
	dict := cb.mcu.Dictionary()
	h := crc32.NewIEEE()
	_, _ = h.Write([]byte{byte(cb.nextOID)})
	for _, c := range cb.commands {
		b, err := dict.EncodeCommand(c.Name, c.Params)
		if err != nil {
			return 0, err
		}
		_, _ = h.Write([]byte{byte(len(b))})
		_, _ = h.Write(b)
	}
	return h.Sum32(), nil
}

// Apply queries the MCU state, allocates OIDs, sends all queued config commands,
// and finalizes the configuration with its computed CRC32.
//
// If the MCU is already configured with the exact same CRC, Apply succeeds
// immediately without re-sending configuration commands.
func (cb *ConfigBuilder) Apply(ctx context.Context) (uint32, error) {
	if cb.applied {
		return cb.CRC()
	}
	targetCRC, err := cb.CRC()
	if err != nil {
		return 0, err
	}

	state, err := cb.mcu.GetConfig(ctx)
	if err != nil {
		return 0, fmt.Errorf("klipper: get_config before apply: %w", err)
	}
	if state.Shutdown {
		return 0, ErrShutdown
	}
	if state.Configured {
		if state.CRC == targetCRC {
			cb.applied = true
			return targetCRC, nil
		}
		return 0, fmt.Errorf("%w: MCU crc=0x%08x differs from target crc=0x%08x (reset MCU first)", ErrAlreadyConfigured, state.CRC, targetCRC)
	}

	if cb.nextOID > 0 {
		if err := cb.mcu.AllocateOIDs(ctx, uint8(cb.nextOID)); err != nil {
			return 0, fmt.Errorf("klipper: allocate_oids(%d): %w", cb.nextOID, err)
		}
	}
	if err := cb.mcu.SendBatch(ctx, cb.commands); err != nil {
		return 0, fmt.Errorf("klipper: send config commands: %w", err)
	}
	if err := cb.mcu.FinalizeConfig(ctx, targetCRC); err != nil {
		return 0, fmt.Errorf("klipper: finalize_config(0x%08x): %w", targetCRC, err)
	}
	cb.applied = true
	return targetCRC, nil
}
