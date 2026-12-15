// Package sim provides an in-memory virtual Klipper MCU speaking the real
// Klipper binary wire protocol. It is useful for running examples without
// physical hardware and for integration testing applications built on klipper.
package sim

import (
	"bytes"
	"compress/zlib"
	_ "embed"
	"io"
	"math"
	"sync"
	"time"

	klipper "CNCManager/src/cmd/test/Kllipper"
)

//go:embed stm32f407xx_dictionary.json
var defaultDictJSON []byte

// VirtualMCU simulates a Klipper STM32F407 microcontroller over an in-memory Transport.
type VirtualMCU struct {
	hostReader *io.PipeReader
	hostWriter *io.PipeWriter
	mcuReader  *io.PipeReader
	mcuWriter  *io.PipeWriter

	dict       *klipper.Dictionary
	compressed []byte
	clockBase  time.Time

	mu          sync.Mutex
	nextSeq     byte
	configured  bool
	configCRC   uint32
	shutdown    bool
	stepperDir  map[uint8]bool
	stepperPos  map[uint8]int32
	digitalOut  map[uint8]bool
	pwmValue    map[uint8]float64
	endstopTrig map[uint8]bool
	trsyncHome  map[uint8]uint8 // stepper/endstop trsync bindings
	tempC       float64         // Simulated heater/ambient temperature (°C)
	closeOnce   sync.Once
}

// New creates and starts a VirtualMCU with the embedded STM32F407 Klipper dictionary.
func New() (*VirtualMCU, error) {
	return NewWithDictionary(defaultDictJSON)
}

// NewWithDictionary creates and starts a VirtualMCU serving the given dictionary JSON.
func NewWithDictionary(dictJSON []byte) (*VirtualMCU, error) {
	dict, err := klipper.ParseDictionary(dictJSON)
	if err != nil {
		return nil, err
	}
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	if _, err := zw.Write(dictJSON); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}

	hr, mw := io.Pipe()
	mr, hw := io.Pipe()

	v := &VirtualMCU{
		hostReader:  hr,
		hostWriter:  hw,
		mcuReader:   mr,
		mcuWriter:   mw,
		dict:        dict,
		compressed:  zbuf.Bytes(),
		clockBase:   time.Now(),
		stepperDir:  make(map[uint8]bool),
		stepperPos:  make(map[uint8]int32),
		digitalOut:  make(map[uint8]bool),
		pwmValue:    make(map[uint8]float64),
		endstopTrig: make(map[uint8]bool),
		trsyncHome:  make(map[uint8]uint8),
		tempC:       24.5,
	}
	go v.serve()
	return v, nil
}

// Transport returns the host-side Transport to pass to klipper.Connect.
func (v *VirtualMCU) Transport() klipper.Transport {
	return &pipeTransport{r: v.hostReader, w: v.hostWriter, onClose: v.Close}
}

// Close shuts down the virtual MCU and closes its pipes.
func (v *VirtualMCU) Close() {
	v.closeOnce.Do(func() {
		_ = v.hostWriter.Close()
		_ = v.mcuWriter.Close()
		_ = v.hostReader.Close()
		_ = v.mcuReader.Close()
	})
}

// SetTemperature sets the simulated thermistor temperature in °C.
func (v *VirtualMCU) SetTemperature(tempC float64) {
	v.mu.Lock()
	v.tempC = tempC
	v.mu.Unlock()
}

func (v *VirtualMCU) currentClock64() uint64 {
	dt := time.Since(v.clockBase).Seconds()
	return uint64(dt * float64(v.dict.Info.ClockFreq))
}

func (v *VirtualMCU) sendFrame(payload []byte) {
	v.mu.Lock()
	seq := v.nextSeq
	v.mu.Unlock()
	fr, err := klipper.EncodeFrame(seq, payload)
	if err != nil {
		return
	}
	_, _ = v.mcuWriter.Write(fr)
}

func (v *VirtualMCU) emitResponse(name string, params klipper.Params) {
	spec, ok := v.dict.Response(name)
	if !ok {
		return
	}
	b, err := v.dict.EncodeMessageSpec(spec, params)
	if err != nil {
		return
	}
	v.sendFrame(b)
}

func (v *VirtualMCU) serve() {
	var dec klipper.FrameDecoder
	buf := make([]byte, 256)
	for {
		n, err := v.mcuReader.Read(buf)
		if n > 0 {
			dec.Feed(buf[:n])
			for {
				fr, ok := dec.Next()
				if !ok {
					break
				}
				v.handleFrame(fr)
			}
		}
		if err != nil {
			return
		}
	}
}

func (v *VirtualMCU) handleFrame(fr klipper.Frame) {
	v.mu.Lock()
	if fr.Seq != v.nextSeq {
		v.mu.Unlock()
		v.sendFrame(nil)
		return
	}
	v.nextSeq = (v.nextSeq + 1) & klipper.MsgSeqMask
	v.mu.Unlock()

	if fr.IsAck() {
		v.sendFrame(nil)
		return
	}

	pos := 0
	for pos < len(fr.Payload) {
		msg, err := v.dict.DecodeCommand(fr.Payload, &pos)
		if err != nil {
			break
		}
		v.exec(msg)
	}
	v.sendFrame(nil)
}

func (v *VirtualMCU) exec(msg klipper.Message) {
	switch msg.Name {
	case "identify":
		off := int(msg.Uint32("offset"))
		cnt := int(msg.Uint8("count"))
		var chunk []byte
		if off < len(v.compressed) {
			end := off + cnt
			if end > len(v.compressed) {
				end = len(v.compressed)
			}
			chunk = v.compressed[off:end]
		}
		v.emitResponse("identify_response", klipper.Params{"offset": uint32(off), "data": chunk})

	case "get_config":
		v.mu.Lock()
		cfg, crc, shut := v.configured, v.configCRC, v.shutdown
		v.mu.Unlock()
		v.emitResponse("config", klipper.Params{
			"is_config":   cfg,
			"crc":         crc,
			"is_shutdown": shut,
			"move_count":  uint16(128),
		})

	case "get_clock":
		v.emitResponse("clock", klipper.Params{"clock": uint32(v.currentClock64())})

	case "get_uptime":
		clk := v.currentClock64()
		v.emitResponse("uptime", klipper.Params{"high": uint32(clk >> 32), "clock": uint32(clk)})

	case "finalize_config":
		v.mu.Lock()
		v.configured = true
		v.configCRC = msg.Uint32("crc")
		v.mu.Unlock()

	case "emergency_stop":
		v.mu.Lock()
		v.shutdown = true
		v.mu.Unlock()
		v.emitResponse("shutdown", klipper.Params{
			"clock":            uint32(v.currentClock64()),
			"static_string_id": uint16(8), // "Command request"
		})

	case "clear_shutdown":
		v.mu.Lock()
		v.shutdown = false
		v.mu.Unlock()

	case "debug_ping":
		v.emitResponse("pong", klipper.Params{"data": msg.Bytes("data")})

	case "set_next_step_dir":
		v.mu.Lock()
		v.stepperDir[msg.Uint8("oid")] = msg.Bool("dir")
		v.mu.Unlock()

	case "queue_step":
		oid := msg.Uint8("oid")
		cnt := int32(msg.Uint16("count"))
		v.mu.Lock()
		if v.stepperDir[oid] {
			v.stepperPos[oid] += cnt
		} else {
			v.stepperPos[oid] -= cnt
		}
		v.mu.Unlock()

	case "stepper_get_position":
		oid := msg.Uint8("oid")
		v.mu.Lock()
		pos := v.stepperPos[oid]
		v.mu.Unlock()
		v.emitResponse("stepper_position", klipper.Params{"oid": oid, "pos": pos})

	case "endstop_query_state":
		oid := msg.Uint8("oid")
		v.mu.Lock()
		trig := v.endstopTrig[oid]
		v.mu.Unlock()
		v.emitResponse("endstop_state", klipper.Params{
			"oid":        oid,
			"homing":     false,
			"next_clock": uint32(v.currentClock64()),
			"pin_value":  trig,
		})

	case "endstop_home":
		sampleCount := msg.Uint8("sample_count")
		trOID := msg.Uint8("trsync_oid")
		reason := msg.Uint8("trigger_reason")
		if sampleCount > 0 {
			// Simulate endstop hitting shortly after homing starts.
			go func(tr uint8, r uint8) {
				time.Sleep(35 * time.Millisecond)
				v.emitResponse("trsync_state", klipper.Params{
					"oid":            tr,
					"can_trigger":    false,
					"trigger_reason": r,
					"clock":          uint32(v.currentClock64()),
				})
			}(trOID, reason)
		}

	case "update_digital_out":
		v.mu.Lock()
		v.digitalOut[msg.Uint8("oid")] = msg.Bool("value")
		v.mu.Unlock()

	case "query_analog_in":
		oid := msg.Uint8("oid")
		samples := msg.Uint8("sample_count")
		if samples > 0 {
			v.mu.Lock()
			tempC := v.tempC
			v.mu.Unlock()
			raw := tempCToADCRaw(tempC, v.dict.Info.ADCMax, samples)
			v.emitResponse("analog_in_state", klipper.Params{
				"oid":        oid,
				"next_clock": msg.Uint32("clock"),
				"value":      raw,
			})
		}
	}
}

// tempCToADCRaw converts °C back into raw oversampled ADC counts for a standard 100k NTC (Beta=3950, pullup=4700).
func tempCToADCRaw(tempC float64, adcMax uint16, samples uint8) uint16 {
	const (
		rPullup = 4700.0
		rNom    = 100000.0
		tNomK   = 25.0 + 273.15
		beta    = 3950.0
	)
	tK := tempC + 273.15
	r := rNom * math.Exp(beta*(1.0/tK-1.0/tNomK))
	norm := r / (r + rPullup)
	val := math.Round(norm * float64(adcMax) * float64(samples))
	if val < 0 {
		return 0
	}
	if val > 65535 {
		return 65535
	}
	return uint16(val)
}

type pipeTransport struct {
	r       *io.PipeReader
	w       *io.PipeWriter
	onClose func()
}

func (p *pipeTransport) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *pipeTransport) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *pipeTransport) Close() error {
	p.onClose()
	return nil
}
