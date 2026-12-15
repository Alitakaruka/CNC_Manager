package klipper

import (
	"context"
	"fmt"
	"math"
)

// SPIConfig configures a hardware or software SPI peripheral on the MCU.
type SPIConfig struct {
	// CSPin is the chip-select pin name (e.g. "PA4") or numeric ID.
	// Leave nil to configure SPI without a CS pin ("config_spi_without_cs").
	CSPin        any
	CSActiveHigh bool

	// Hardware SPI bus name (e.g. "spi1") or numeric spi_bus enum ID.
	// Mutually exclusive with SoftwareBus.
	Bus any
	// SoftwareBus configures bit-banged SPI pins when non-nil.
	SoftwareBus *SoftwareSPIBus

	// Mode is the SPI clock polarity/phase mode (0..3).
	Mode uint32
	// Rate is the SPI clock speed in Hz.
	Rate uint32

	// Optional ShutdownMsg sent over SPI when the MCU enters shutdown.
	ShutdownMsg []byte
}

// SoftwareSPIBus defines the GPIO pins for a software bit-banged SPI bus.
type SoftwareSPIBus struct {
	MISOPin any
	MOSIPin any
	SCLKPin any
}

// SPI represents a configured Klipper SPI device OID.
type SPI struct {
	mcu *MCU
	oid uint8
}

// SPI registers an SPI device on the ConfigBuilder and returns its handle.
func (cb *ConfigBuilder) SPI(cfg SPIConfig) (*SPI, error) {
	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}
	if cfg.CSPin != nil {
		err = cb.AddCommand("config_spi", Params{
			"oid":            oid,
			"pin":            cfg.CSPin,
			"cs_active_high": cfg.CSActiveHigh,
		})
	} else {
		err = cb.AddCommand("config_spi_without_cs", Params{
			"oid": oid,
		})
	}
	if err != nil {
		return nil, err
	}

	if cfg.SoftwareBus != nil {
		err = cb.AddCommand("spi_set_software_bus", Params{
			"oid":      oid,
			"miso_pin": cfg.SoftwareBus.MISOPin,
			"mosi_pin": cfg.SoftwareBus.MOSIPin,
			"sclk_pin": cfg.SoftwareBus.SCLKPin,
			"mode":     cfg.Mode,
			"rate":     cfg.Rate,
		})
		if err != nil {
			return nil, err
		}
	} else if cfg.Bus != nil {
		err = cb.AddCommand("spi_set_bus", Params{
			"oid":     oid,
			"spi_bus": cfg.Bus,
			"mode":    cfg.Mode,
			"rate":    cfg.Rate,
		})
		if err != nil {
			return nil, err
		}
	}

	if len(cfg.ShutdownMsg) > 0 {
		shutOID, err := cb.AllocOID()
		if err != nil {
			return nil, err
		}
		err = cb.AddCommand("config_spi_shutdown", Params{
			"oid":          shutOID,
			"spi_oid":      oid,
			"shutdown_msg": cfg.ShutdownMsg,
		})
		if err != nil {
			return nil, err
		}
	}

	return &SPI{mcu: cb.mcu, oid: oid}, nil
}

// OID returns the MCU object ID assigned to this SPI device.
func (s *SPI) OID() uint8 { return s.oid }

// Send transmits data over SPI without returning MISO bytes.
func (s *SPI) Send(ctx context.Context, data []byte) error {
	return s.mcu.Send(ctx, "spi_send", Params{
		"oid":  s.oid,
		"data": data,
	})
}

// Transfer performs a full-duplex SPI transaction and returns the received MISO bytes.
func (s *SPI) Transfer(ctx context.Context, data []byte) ([]byte, error) {
	msg, err := s.mcu.CallOID(ctx, "spi_transfer", "spi_transfer_response", s.oid, Params{
		"oid":  s.oid,
		"data": data,
	})
	if err != nil {
		return nil, err
	}
	return msg.Bytes("response"), nil
}

// I2CConfig configures a hardware I2C peripheral device on the MCU.
type I2CConfig struct {
	// Bus is a symbolic I2C bus name (e.g. "i2c1") or numeric i2c_bus enum ID.
	Bus     any
	Rate    uint32 // Bus speed in Hz (e.g. 100000 or 400000).
	Address uint32 // 7-bit I2C slave address.
}

// I2C represents a configured Klipper I2C device OID.
type I2C struct {
	mcu *MCU
	oid uint8
}

// I2C registers an I2C device on the ConfigBuilder and returns its handle.
func (cb *ConfigBuilder) I2C(cfg I2CConfig) (*I2C, error) {
	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}
	err = cb.AddCommand("config_i2c", Params{
		"oid":     oid,
		"i2c_bus": cfg.Bus,
		"rate":    cfg.Rate,
		"address": cfg.Address,
	})
	if err != nil {
		return nil, err
	}
	return &I2C{mcu: cb.mcu, oid: oid}, nil
}

// OID returns the MCU object ID assigned to this I2C device.
func (i *I2C) OID() uint8 { return i.oid }

// Write sends data bytes to the I2C device.
func (i *I2C) Write(ctx context.Context, data []byte) error {
	return i.mcu.Send(ctx, "i2c_write", Params{
		"oid":  i.oid,
		"data": data,
	})
}

// Read writes optional register selector bytes reg and reads readLen bytes from the I2C device.
func (i *I2C) Read(ctx context.Context, reg []byte, readLen uint32) ([]byte, error) {
	if reg == nil {
		reg = []byte{}
	}
	msg, err := i.mcu.CallOID(ctx, "i2c_read", "i2c_read_response", i.oid, Params{
		"oid":      i.oid,
		"reg":      reg,
		"read_len": readLen,
	})
	if err != nil {
		return nil, err
	}
	return msg.Bytes("response"), nil
}

// ModifyBits performs an atomic read-modify-write on register reg using Klipper's
// interleaved clear_bits + set_bits payload.
func (i *I2C) ModifyBits(ctx context.Context, reg, clearSetBits []byte) error {
	return i.mcu.Send(ctx, "i2c_modify_bits", Params{
		"oid":            i.oid,
		"reg":            reg,
		"clear_set_bits": clearSetBits,
	})
}

// TMCUARTConfig configures a single-wire or two-wire Trinamic (TMC2208/2209/2225/2226) UART interface.
type TMCUARTConfig struct {
	RXPin    any
	TXPin    any    // Defaults to RXPin (single-wire UART) if nil.
	PullUp   bool
	BaudRate uint32 // Defaults to 40000 if BitTime is 0.
	BitTime  uint32 // Overrides BaudRate when non-zero (in MCU clock ticks per bit).
}

// TMCUART represents a configured Klipper TMC UART OID.
type TMCUART struct {
	mcu *MCU
	oid uint8
}

// TMCUART registers a TMC UART interface on the ConfigBuilder and returns its handle.
func (cb *ConfigBuilder) TMCUART(cfg TMCUARTConfig) (*TMCUART, error) {
	rxPin := cfg.RXPin
	pullUp := cfg.PullUp
	if s, ok := cfg.RXPin.(string); ok {
		ps := ParsePinSpec(s)
		rxPin = ps.Name
		pullUp = pullUp || ps.PullUp
	}
	txPin := cfg.TXPin
	if txPin == nil {
		txPin = rxPin
	} else if s, ok := txPin.(string); ok {
		txPin = ParsePinSpec(s).Name
	}

	bitTime := cfg.BitTime
	if bitTime == 0 {
		baud := cfg.BaudRate
		if baud == 0 {
			baud = 40000
		}
		freq := cb.mcu.Clock().Freq()
		if freq == 0 {
			return nil, fmt.Errorf("%w: cannot compute TMCUART bit_time without CLOCK_FREQ", ErrInvalidParam)
		}
		bitTime = uint32(math.Round(float64(freq) / float64(baud)))
	}

	oid, err := cb.AllocOID()
	if err != nil {
		return nil, err
	}
	err = cb.AddCommand("config_tmcuart", Params{
		"oid":      oid,
		"rx_pin":   rxPin,
		"pull_up":  pullUp,
		"tx_pin":   txPin,
		"bit_time": bitTime,
	})
	if err != nil {
		return nil, err
	}
	return &TMCUART{mcu: cb.mcu, oid: oid}, nil
}

// OID returns the MCU object ID assigned to this TMC UART interface.
func (t *TMCUART) OID() uint8 { return t.oid }

// Send writes a TMC UART frame and reads readLen reply bytes from the driver.
func (t *TMCUART) Send(ctx context.Context, write []byte, readLen uint8) ([]byte, error) {
	msg, err := t.mcu.CallOID(ctx, "tmcuart_send", "tmcuart_response", t.oid, Params{
		"oid":   t.oid,
		"write": write,
		"read":  readLen,
	})
	if err != nil {
		return nil, err
	}
	return msg.Bytes("read"), nil
}
