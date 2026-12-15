package klipper

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func loadTestDictionaryJSON(t *testing.T) []byte {
	t.Helper()
	candidates := []string{
		filepath.Join("testdata", "stm32f407xx_dictionary.json"),
		filepath.Join("..", "..", "..", "klipper_dictionary.json"),
	}
	for _, p := range candidates {
		if b, err := os.ReadFile(p); err == nil {
			return b
		}
	}
	t.Fatalf("could not find stm32f407xx_dictionary.json")
	return nil
}

// --- Protocol unit tests ---

func TestCRC16(t *testing.T) {
	// Empty ACK packet with seq=0: [0x05, 0x10]
	crc := CRC16([]byte{0x05, 0x10})
	if crc == 0 || crc == 0xffff {
		t.Fatalf("unexpected CRC16: 0x%04x", crc)
	}
	// Deterministic check
	if crc2 := CRC16([]byte{0x05, 0x10}); crc != crc2 {
		t.Fatalf("non-deterministic CRC16")
	}
	// Bit flip must change CRC
	if crc3 := CRC16([]byte{0x05, 0x11}); crc == crc3 {
		t.Fatalf("CRC16 collision on 1-bit diff")
	}
}

func TestVLQRoundTrip(t *testing.T) {
	cases := []int32{
		0, 1, -1, 31, 32, 95, 96, -32, -33,
		127, 128, -128, -129,
		4095, 4096, -4096, -4097,
		12287, 12288, -524288, 1572864,
		0x0fffffff, -0x04000000,
		0x7fffffff, -0x80000000,
		// Negative Klipper response IDs from real stm32f407xx dictionary:
		-26, -27, -28, -29, -30, -31, -32,
	}
	for _, want := range cases {
		enc := EncodeVLQ(int64(want))
		pos := 0
		got, err := DecodeVLQ(enc, &pos)
		if err != nil {
			t.Fatalf("DecodeVLQ(%d) failed: %v (bytes=%x)", want, err, enc)
		}
		if pos != len(enc) {
			t.Fatalf("DecodeVLQ(%d) consumed %d of %d bytes", want, pos, len(enc))
		}
		if got != want {
			t.Fatalf("VLQ round-trip mismatch: want %d, got %d (bytes=%x)", want, got, enc)
		}
	}

	// Unsigned 32-bit values >= 2^31 encoded either as positive int64 or sign-cast int32
	// must both decode to the exact same uint32 bit pattern.
	u32Cases := []uint32{0, 1, 0x7fffffff, 0x80000000, 0xdeadbeef, 0xfffffffe, 0xffffffff}
	for _, want := range u32Cases {
		for _, enc := range [][]byte{EncodeVLQ(int64(want)), EncodeVLQ(int64(int32(want)))} {
			pos := 0
			got, err := DecodeVLQ(enc, &pos)
			if err != nil {
				t.Fatalf("DecodeVLQ(0x%08x) err: %v", want, err)
			}
			if uint32(got) != want {
				t.Fatalf("uint32 VLQ mismatch: want 0x%08x, got 0x%08x (bytes=%x)", want, uint32(got), enc)
			}
		}
	}
}

func TestFrameDecoderRecoveryAndSplitting(t *testing.T) {
	f1, err := EncodeFrame(3, []byte{0x01, 0x00, 0x28})
	if err != nil {
		t.Fatal(err)
	}
	f2, err := EncodeFrame(4, nil) // ACK
	if err != nil {
		t.Fatal(err)
	}
	// Corrupted frame (flipped CRC byte)
	corrupt := append([]byte(nil), f1...)
	corrupt[len(corrupt)-2] ^= 0xff

	// Stream: noise + corrupted frame + split valid f1 + garbage + valid f2
	var stream []byte
	stream = append(stream, 0xff, 0x00, 0x10, 0x7e)
	stream = append(stream, corrupt...)
	stream = append(stream, f1...)
	stream = append(stream, 0x05, 0x10, 0xaa, 0xbb, 0xcc) // fake header bad sync/crc
	stream = append(stream, f2...)

	var dec FrameDecoder
	var frames []Frame
	// Feed 1 byte at a time to verify arbitrary chunk splitting!
	for _, b := range stream {
		dec.Feed([]byte{b})
		for {
			fr, ok := dec.Next()
			if !ok {
				break
			}
			frames = append(frames, fr)
		}
	}

	if len(frames) != 2 {
		t.Fatalf("expected 2 valid frames, got %d: %+v", len(frames), frames)
	}
	if frames[0].Seq != 3 || !bytes.Equal(frames[0].Payload, []byte{0x01, 0x00, 0x28}) {
		t.Fatalf("frame 0 mismatch: %+v", frames[0])
	}
	if frames[1].Seq != 4 || !frames[1].IsAck() {
		t.Fatalf("frame 1 mismatch: %+v", frames[1])
	}
}

func TestDictionaryParsingRealSTM32(t *testing.T) {
	raw := loadTestDictionaryJSON(t)
	dict, err := ParseDictionary(raw)
	if err != nil {
		t.Fatalf("ParseDictionary: %v", err)
	}

	if dict.Info.MCU != "stm32f407xx" {
		t.Fatalf("expected MCU stm32f407xx, got %q", dict.Info.MCU)
	}
	if dict.Info.ClockFreq != 168000000 {
		t.Fatalf("expected CLOCK_FREQ 168000000, got %d", dict.Info.ClockFreq)
	}
	if dict.Info.ADCMax != 4095 || dict.Info.PWMMax != 255 {
		t.Fatalf("unexpected ADCMax=%d PWMMax=%d", dict.Info.ADCMax, dict.Info.PWMMax)
	}
	if !dict.Info.StepperBothEdge {
		t.Fatalf("expected StepperBothEdge=true")
	}
	if len(dict.Info.ReservedPins["USB"]) != 2 {
		t.Fatalf("expected USB reserved pins, got %v", dict.Info.ReservedPins)
	}
	if len(dict.Info.BusPins["spi1"]) != 3 {
		t.Fatalf("expected spi1 bus pins, got %v", dict.Info.BusPins["spi1"])
	}

	// Verify expanded pin ranges PA0..PI15 + ADC_TEMPERATURE
	pinTests := map[string]uint32{
		"PA0":             0,
		"PA5":             5,
		"PA15":            15,
		"PB0":             16,
		"PC13":            45,
		"PI15":            143,
		"ADC_TEMPERATURE": 254,
	}
	for name, wantID := range pinTests {
		id, err := dict.ResolvePin(name)
		if err != nil || id != wantID {
			t.Fatalf("ResolvePin(%q) = (%d, %v), want %d", name, id, err, wantID)
		}
		back, ok := dict.PinName(wantID)
		if !ok || back != name {
			t.Fatalf("PinName(%d) = (%q, %v), want %q", wantID, back, ok, name)
		}
	}

	// Verify static_string_id reverse lookup
	if s := dict.StaticString(3); s != "Timer too close" {
		t.Fatalf("StaticString(3) = %q, want 'Timer too close'", s)
	}

	// Verify negative response IDs decode properly
	for _, negResp := range []string{"buttons_state", "counter_state", "neopixel_result", "tmcuart_response", "mpu9250_data"} {
		spec, ok := dict.Response(negResp)
		if !ok {
			t.Fatalf("missing response %q", negResp)
		}
		if spec.ID >= 0 {
			t.Fatalf("expected negative ID for %q, got %d", negResp, spec.ID)
		}
	}

	// Verify ParsePinSpec
	ps := ParsePinSpec("^!PA5")
	if ps.Name != "PA5" || !ps.PullUp || !ps.Invert || ps.PullDown {
		t.Fatalf("ParsePinSpec mismatch: %+v", ps)
	}
}

// --- Full In-Memory Mock Klipper MCU ---

type mockMCU struct {
	hostReader *io.PipeReader
	hostWriter *io.PipeWriter
	mcuReader  *io.PipeReader
	mcuWriter  *io.PipeWriter

	dict       *Dictionary
	compressed []byte

	mu          sync.Mutex
	nextSeq     byte
	configured  bool
	configCRC   uint32
	shutdown    bool
	oidCount    uint8
	clockBase   time.Time
	clockOffset uint64
	stepperPos  map[uint8]int32
	received    []Message
	dropNext    atomic.Int32
	closeOnce   sync.Once
}

func newMockMCU(t *testing.T, dictJSON []byte, initialSeq byte) *mockMCU {
	t.Helper()
	dict, err := ParseDictionary(dictJSON)
	if err != nil {
		t.Fatalf("mock ParseDictionary: %v", err)
	}
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	if _, err := zw.Write(dictJSON); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	hr, mw := io.Pipe()
	mr, hw := io.Pipe()

	m := &mockMCU{
		hostReader:  hr,
		hostWriter:  hw,
		mcuReader:   mr,
		mcuWriter:   mw,
		dict:        dict,
		compressed:  zbuf.Bytes(),
		nextSeq:     initialSeq & MsgSeqMask,
		clockBase:   time.Now(),
		clockOffset: 0x00000001_00000000, // Start above 2^32 to exercise 64-bit uptime!
		stepperPos:  make(map[uint8]int32),
	}
	go m.serve()
	return m
}

func (m *mockMCU) Transport() Transport {
	return &pipeTransport{r: m.hostReader, w: m.hostWriter, onClose: m.Close}
}

func (m *mockMCU) Close() {
	m.closeOnce.Do(func() {
		_ = m.hostWriter.Close()
		_ = m.mcuWriter.Close()
		_ = m.hostReader.Close()
		_ = m.mcuReader.Close()
	})
}

func (m *mockMCU) currentClock64() uint64 {
	dt := time.Since(m.clockBase).Seconds()
	return m.clockOffset + uint64(dt*float64(m.dict.Info.ClockFreq))
}

func (m *mockMCU) sendFrame(payload []byte) {
	m.mu.Lock()
	seq := m.nextSeq
	m.mu.Unlock()
	fr, err := EncodeFrame(seq, payload)
	if err != nil {
		return
	}
	_, _ = m.mcuWriter.Write(fr)
}

func (m *mockMCU) emitResponse(name string, params Params) {
	spec, ok := m.dict.Response(name)
	if !ok {
		return
	}
	b, err := m.dict.EncodeMessageSpec(spec, params)
	if err != nil {
		return
	}
	m.sendFrame(b)
}

func (m *mockMCU) emitMultiResponse(items []struct {
	name   string
	params Params
}) {
	var buf []byte
	for _, it := range items {
		spec, ok := m.dict.Response(it.name)
		if !ok {
			continue
		}
		b, err := m.dict.EncodeMessageSpec(spec, it.params)
		if err != nil {
			continue
		}
		buf = append(buf, b...)
	}
	m.sendFrame(buf)
}

func (m *mockMCU) serve() {
	var dec FrameDecoder
	buf := make([]byte, 256)
	for {
		n, err := m.mcuReader.Read(buf)
		if n > 0 {
			dec.Feed(buf[:n])
			for {
				fr, ok := dec.Next()
				if !ok {
					break
				}
				m.handleFrame(fr)
			}
		}
		if err != nil {
			return
		}
	}
}

func (m *mockMCU) handleFrame(fr Frame) {
	if m.dropNext.Load() > 0 {
		if m.dropNext.Add(-1) >= 0 {
			return
		}
	}

	m.mu.Lock()
	expected := m.nextSeq
	if fr.Seq != expected {
		// NAK: send empty ACK carrying expected sequence number.
		m.mu.Unlock()
		m.sendFrame(nil)
		return
	}
	m.nextSeq = (m.nextSeq + 1) & MsgSeqMask
	m.mu.Unlock()

	if fr.IsAck() {
		m.sendFrame(nil)
		return
	}

	// Decode all concatenated commands inside the frame.
	pos := 0
	for pos < len(fr.Payload) {
		msg, err := m.dict.DecodeCommand(fr.Payload, &pos)
		if err != nil {
			break
		}
		m.mu.Lock()
		m.received = append(m.received, msg)
		m.mu.Unlock()
		m.executeCommand(msg)
	}
	// Send trailing ACK carrying updated nextSeq.
	m.sendFrame(nil)
}

func (m *mockMCU) executeCommand(msg Message) {
	switch msg.Name {
	case "identify":
		off := int(msg.Uint32("offset"))
		cnt := int(msg.Uint8("count"))
		var chunk []byte
		if off < len(m.compressed) {
			end := off + cnt
			if end > len(m.compressed) {
				end = len(m.compressed)
			}
			chunk = m.compressed[off:end]
		}
		m.emitResponse("identify_response", Params{
			"offset": uint32(off),
			"data":   chunk,
		})
	case "get_config":
		m.mu.Lock()
		cfg, crc, shut := m.configured, m.configCRC, m.shutdown
		m.mu.Unlock()
		m.emitResponse("config", Params{
			"is_config":   cfg,
			"crc":         crc,
			"is_shutdown": shut,
			"move_count":  uint16(128),
		})
	case "get_clock":
		m.emitResponse("clock", Params{
			"clock": uint32(m.currentClock64()),
		})
	case "get_uptime":
		clk := m.currentClock64()
		m.emitResponse("uptime", Params{
			"high":  uint32(clk >> 32),
			"clock": uint32(clk),
		})
	case "allocate_oids":
		m.mu.Lock()
		m.oidCount = msg.Uint8("count")
		m.mu.Unlock()
	case "finalize_config":
		m.mu.Lock()
		m.configured = true
		m.configCRC = msg.Uint32("crc")
		m.mu.Unlock()
	case "emergency_stop":
		m.mu.Lock()
		m.shutdown = true
		m.mu.Unlock()
		m.emitResponse("shutdown", Params{
			"clock":            uint32(m.currentClock64()),
			"static_string_id": uint16(8), // "Command request"
		})
	case "clear_shutdown":
		m.mu.Lock()
		m.shutdown = false
		m.mu.Unlock()
	case "debug_ping":
		m.emitResponse("pong", Params{"data": msg.Bytes("data")})
	case "debug_read":
		m.emitResponse("debug_result", Params{"val": uint32(0x12345678)})
	case "queue_step":
		oid := msg.Uint8("oid")
		cnt := int32(msg.Uint16("count"))
		m.mu.Lock()
		m.stepperPos[oid] += cnt
		m.mu.Unlock()
	case "stepper_get_position":
		oid := msg.Uint8("oid")
		m.mu.Lock()
		p := m.stepperPos[oid]
		m.mu.Unlock()
		m.emitResponse("stepper_position", Params{"oid": oid, "pos": p})
	case "endstop_query_state":
		oid := msg.Uint8("oid")
		m.emitResponse("endstop_state", Params{
			"oid":        oid,
			"homing":     false,
			"next_clock": uint32(m.currentClock64()),
			"pin_value":  true,
		})
	case "endstop_home":
		sampleCount := msg.Uint8("sample_count")
		trOID := msg.Uint8("trsync_oid")
		reason := msg.Uint8("trigger_reason")
		if sampleCount > 0 {
			go func(tr, r uint8) {
				time.Sleep(20 * time.Millisecond)
				m.emitResponse("trsync_state", Params{
					"oid":            tr,
					"can_trigger":    false,
					"trigger_reason": r,
					"clock":          uint32(m.currentClock64()),
				})
			}(trOID, reason)
		}
	case "query_analog_in":
		oid := msg.Uint8("oid")
		cnt := msg.Uint8("sample_count")
		m.emitResponse("analog_in_state", Params{
			"oid":        oid,
			"next_clock": msg.Uint32("clock"),
			"value":      uint16(2048) * uint16(cnt),
		})
	case "spi_transfer":
		oid := msg.Uint8("oid")
		in := msg.Bytes("data")
		resp := make([]byte, len(in))
		for i, b := range in {
			resp[i] = b ^ 0x55
		}
		m.emitResponse("spi_transfer_response", Params{"oid": oid, "response": resp})
	case "i2c_read":
		oid := msg.Uint8("oid")
		readLen := int(msg.Uint32("read_len"))
		resp := make([]byte, readLen)
		for i := range resp {
			resp[i] = byte(0xa0 + i)
		}
		m.emitResponse("i2c_read_response", Params{"oid": oid, "response": resp})
	case "tmcuart_send":
		oid := msg.Uint8("oid")
		readLen := int(msg.Uint8("read"))
		resp := make([]byte, readLen)
		for i := range resp {
			resp[i] = byte(0x05 + i)
		}
		m.emitResponse("tmcuart_response", Params{"oid": oid, "read": resp})
	case "neopixel_send":
		oid := msg.Uint8("oid")
		m.emitResponse("neopixel_result", Params{"oid": oid, "success": true})
	case "query_adxl345_status":
		oid := msg.Uint8("oid")
		m.emitResponse("adxl345_status", Params{
			"oid":           oid,
			"clock":         uint32(m.currentClock64()),
			"query_ticks":   uint32(100),
			"next_sequence": uint16(42),
			"buffered":      uint8(10),
			"fifo":          uint8(4),
			"limit_count":   uint16(0),
		})
	case "query_mpu9250_status":
		oid := msg.Uint8("oid")
		m.emitResponse("mpu9250_status", Params{
			"oid":           oid,
			"clock":         uint32(m.currentClock64()),
			"query_ticks":   uint32(200),
			"next_sequence": uint16(7),
			"buffered":      uint8(6),
			"fifo":          uint32(12),
			"limit_count":   uint16(1),
		})
	}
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

// --- Full Integration Tests ---

func TestConnectIdentifyAndSequenceSync(t *testing.T) {
	dictJSON := loadTestDictionaryJSON(t)
	// Start MCU at a non-zero sequence number (e.g. 11) to verify handshake resync!
	mock := newMockMCU(t, dictJSON, 11)
	defer mock.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mcu, err := Connect(ctx, mock.Transport(), WithRetryTimeout(50*time.Millisecond))
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer mcu.Close()

	info := mcu.Info()
	if info.MCU != "stm32f407xx" || info.ClockFreq != 168000000 {
		t.Fatalf("unexpected MCUInfo: %+v", info)
	}
	if !mcu.Clock().IsSynced() {
		t.Fatalf("expected clock to be synced after Connect")
	}

	// Verify GetConfig, GetClock, GetUptime, Ping, DebugRead, SetDigitalOut
	cfg, err := mcu.GetConfig(ctx)
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if cfg.Configured || cfg.Shutdown || cfg.MoveCount != 128 {
		t.Fatalf("unexpected config state: %+v", cfg)
	}

	up, err := mcu.GetUptime(ctx)
	if err != nil {
		t.Fatalf("GetUptime: %v", err)
	}
	if up.High < 1 || up.Ticks < 0x100000000 {
		t.Fatalf("expected 64-bit uptime >= 2^32, got %+v", up)
	}

	pong, err := mcu.Ping(ctx, []byte("klipper-go-api"))
	if err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if string(pong) != "klipper-go-api" {
		t.Fatalf("Ping echo mismatch: %q", string(pong))
	}

	val, err := mcu.DebugRead(ctx, 2, 0x40020000)
	if err != nil || val != 0x12345678 {
		t.Fatalf("DebugRead = (0x%x, %v)", val, err)
	}

	if err := mcu.SetDigitalOut(ctx, "PA5", true); err != nil {
		t.Fatalf("SetDigitalOut: %v", err)
	}

	// Drop 2 consecutive frames to test automatic retransmission & recovery!
	mock.dropNext.Store(2)
	pong2, err := mcu.Ping(ctx, []byte("retry-ok"))
	if err != nil {
		t.Fatalf("Ping after dropped frames failed: %v", err)
	}
	if string(pong2) != "retry-ok" {
		t.Fatalf("Ping2 mismatch: %q", string(pong2))
	}
}

func TestConfigBuilderAndAllPeripherals(t *testing.T) {
	dictJSON := loadTestDictionaryJSON(t)
	mock := newMockMCU(t, dictJSON, 3)
	defer mock.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mcu, err := Connect(ctx, mock.Transport(), WithRetryTimeout(50*time.Millisecond))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer mcu.Close()

	cb := mcu.NewConfig()

	led, err := cb.DigitalOut(DigitalOutConfig{
		Pin:          "!PA5",
		InitialValue: false,
		DefaultValue: false,
		SoftPWMCycle: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("DigitalOut: %v", err)
	}

	fan, err := cb.PWMOut(PWMOutConfig{
		Pin:           "PB0",
		CycleDuration: time.Millisecond,
		DefaultValue:  0,
	})
	if err != nil {
		t.Fatalf("PWMOut: %v", err)
	}

	stepperX, err := cb.Stepper(StepperConfig{
		StepPin:           "PE9",
		DirPin:            "!PF1",
		StepPulseDuration: 2 * time.Microsecond,
	})
	if err != nil {
		t.Fatalf("Stepper: %v", err)
	}

	trsync, err := cb.TRSync()
	if err != nil {
		t.Fatalf("TRSync: %v", err)
	}

	endstopX, err := cb.Endstop(EndstopConfig{
		Pin: "^!PA1",
	})
	if err != nil {
		t.Fatalf("Endstop: %v", err)
	}

	adcTemp, err := cb.AnalogIn(AnalogInConfig{
		Pin: "ADC_TEMPERATURE",
	})
	if err != nil {
		t.Fatalf("AnalogIn: %v", err)
	}

	spiDev, err := cb.SPI(SPIConfig{
		CSPin:       "PA4",
		Bus:         "spi1",
		Mode:        0,
		Rate:        4000000,
		ShutdownMsg: []byte{0x00, 0x00},
	})
	if err != nil {
		t.Fatalf("SPI: %v", err)
	}

	i2cDev, err := cb.I2C(I2CConfig{
		Bus:     "i2c1",
		Rate:    400000,
		Address: 0x68,
	})
	if err != nil {
		t.Fatalf("I2C: %v", err)
	}

	tmc, err := cb.TMCUART(TMCUARTConfig{
		RXPin:    "^PD5",
		BaudRate: 40000,
	})
	if err != nil {
		t.Fatalf("TMCUART: %v", err)
	}

	btns, err := cb.Buttons(ButtonsConfig{
		Pins: []ButtonPin{{Pin: "^PC0"}, {Pin: "^PC1"}},
	})
	if err != nil {
		t.Fatalf("Buttons: %v", err)
	}

	cnt, err := cb.Counter(CounterConfig{Pin: "^PC2"})
	if err != nil {
		t.Fatalf("Counter: %v", err)
	}

	leds, err := cb.Neopixel(NeopixelConfig{
		Pin:      "PB6",
		DataSize: 9,
	})
	if err != nil {
		t.Fatalf("Neopixel: %v", err)
	}

	tc, err := cb.Thermocouple(ThermocoupleConfig{
		SPI:  spiDev,
		Type: "MAX31855",
	})
	if err != nil {
		t.Fatalf("Thermocouple: %v", err)
	}

	adxl, err := cb.ADXL345(spiDev)
	if err != nil {
		t.Fatalf("ADXL345: %v", err)
	}

	mpu, err := cb.MPU9250(i2cDev)
	if err != nil {
		t.Fatalf("MPU9250: %v", err)
	}

	crc, err := cb.Apply(ctx)
	if err != nil {
		t.Fatalf("ConfigBuilder.Apply: %v", err)
	}

	// Verify MCU reports configured with matching CRC and allocated OIDs.
	cfgState, err := mcu.GetConfig(ctx)
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if !cfgState.Configured || cfgState.CRC != crc {
		t.Fatalf("expected configured=true crc=0x%08x, got %+v", crc, cfgState)
	}

	// Verify idempotent re-apply on a fresh ConfigBuilder with same CRC succeeds.
	if mock.oidCount != cb.OIDCount() {
		t.Fatalf("MCU allocated %d OIDs, builder expected %d", mock.oidCount, cb.OIDCount())
	}

	// Exercise DigitalOut + soft PWM
	if err := led.Set(ctx, true); err != nil {
		t.Fatalf("led.Set: %v", err)
	}
	if err := led.QueueDuty(ctx, mcu.Clock().FutureClock32(50*time.Millisecond), 0.5); err != nil {
		t.Fatalf("led.QueueDuty: %v", err)
	}

	// Exercise Hardware PWM
	if err := fan.SetDuty(ctx, mcu.Clock().FutureClock32(50*time.Millisecond), 0.75); err != nil {
		t.Fatalf("fan.SetDuty: %v", err)
	}

	// Exercise Stepper movement + position query + StopOnTrigger
	if err := stepperX.StopOnTrigger(ctx, trsync); err != nil {
		t.Fatalf("stepperX.StopOnTrigger: %v", err)
	}
	if err := stepperX.MoveConstantSpeed(ctx, mcu.Clock().FutureClock32(20*time.Millisecond), 1200, 10000); err != nil {
		t.Fatalf("MoveConstantSpeed: %v", err)
	}
	pos, err := stepperX.GetPosition(ctx)
	if err != nil || pos != 1200 {
		t.Fatalf("GetPosition = (%d, %v), want 1200", pos, err)
	}

	// Exercise Endstop + TRSync
	es, err := endstopX.QueryState(ctx)
	if err != nil {
		t.Fatalf("endstopX.QueryState: %v", err)
	}
	// Pin is inverted (!PA1) and mock returned pin_value=true => Triggered must be false!
	if !es.PinValue || es.Triggered {
		t.Fatalf("unexpected endstop state: %+v", es)
	}
	if err := endstopX.Home(ctx, EndstopHomeParams{
		Clock:         mcu.Clock().FutureClock32(10 * time.Millisecond),
		SampleTicks:   1000,
		SampleCount:   4,
		RestTicks:     5000,
		PinValue:      true,
		TRSync:        trsync,
		TriggerReason: 1,
	}); err != nil {
		t.Fatalf("endstopX.Home: %v", err)
	}

	// Exercise AnalogIn ReadOnce
	reading, err := adcTemp.ReadOnce(ctx, time.Millisecond, 4, 10*time.Millisecond)
	if err != nil {
		t.Fatalf("adcTemp.ReadOnce: %v", err)
	}
	if reading.RawValue != 2048*4 || reading.Normalized < 0.49 || reading.Normalized > 0.51 {
		t.Fatalf("unexpected ADC reading: %+v", reading)
	}

	// Exercise SPI Transfer
	spiResp, err := spiDev.Transfer(ctx, []byte{0x11, 0x22, 0x33})
	if err != nil || !bytes.Equal(spiResp, []byte{0x44, 0x77, 0x66}) {
		t.Fatalf("SPI Transfer = (%x, %v)", spiResp, err)
	}

	// Exercise I2C Read + Write + ModifyBits
	i2cResp, err := i2cDev.Read(ctx, []byte{0x75}, 3)
	if err != nil || !bytes.Equal(i2cResp, []byte{0xa0, 0xa1, 0xa2}) {
		t.Fatalf("I2C Read = (%x, %v)", i2cResp, err)
	}
	if err := i2cDev.ModifyBits(ctx, []byte{0x6b}, []byte{0x01, 0x02}); err != nil {
		t.Fatalf("I2C ModifyBits: %v", err)
	}

	// Exercise TMCUART (negative response ID -28!)
	tmcResp, err := tmc.Send(ctx, []byte{0x05, 0x00, 0x00, 0x48}, 4)
	if err != nil || !bytes.Equal(tmcResp, []byte{0x05, 0x06, 0x07, 0x08}) {
		t.Fatalf("TMCUART Send = (%x, %v)", tmcResp, err)
	}

	// Exercise Neopixel (negative response ID -27!)
	if err := leds.Update(ctx, 0, []byte{255, 0, 0, 0, 255, 0, 0, 0, 255}); err != nil {
		t.Fatalf("Neopixel Update: %v", err)
	}
	ok, err := leds.Send(ctx)
	if err != nil || !ok {
		t.Fatalf("Neopixel Send = (%v, %v)", ok, err)
	}

	// Exercise ADXL345 + MPU9250 (negative response ID -31!)
	adxlSt, err := adxl.Status(ctx)
	if err != nil || adxlSt.NextSequence != 42 {
		t.Fatalf("ADXL345 Status = (%+v, %v)", adxlSt, err)
	}
	mpuSt, err := mpu.Status(ctx)
	if err != nil || mpuSt.NextSequence != 7 || mpuSt.FIFO != 12 {
		t.Fatalf("MPU9250 Status = (%+v, %v)", mpuSt, err)
	}

	// Exercise asynchronous multi-message frame delivery (buttons_state -29 + counter_state -26 + thermocouple_result)!
	btnCh := make(chan ButtonsState, 1)
	cntCh := make(chan CounterState, 1)
	tcCh := make(chan ThermocoupleResult, 1)
	defer btns.OnState(func(s ButtonsState) { btnCh <- s })()
	defer cnt.OnState(func(s CounterState) { cntCh <- s })()
	defer tc.OnResult(func(r ThermocoupleResult) { tcCh <- r })()

	mock.emitMultiResponse([]struct {
		name   string
		params Params
	}{
		{"buttons_state", Params{"oid": btns.OID(), "ack_count": uint8(1), "state": []byte{0x03}}},
		{"counter_state", Params{"oid": cnt.OID(), "next_clock": uint32(1000), "count": uint32(77), "count_clock": uint32(990)}},
		{"thermocouple_result", Params{"oid": tc.OID(), "next_clock": uint32(2000), "value": uint32(0x1234), "fault": uint8(0)}},
	})

	select {
	case bs := <-btnCh:
		if bs.AckCount != 1 || !bytes.Equal(bs.State, []byte{0x03}) {
			t.Fatalf("unexpected ButtonsState: %+v", bs)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for ButtonsState")
	}
	select {
	case cs := <-cntCh:
		if cs.Count != 77 {
			t.Fatalf("unexpected CounterState: %+v", cs)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for CounterState")
	}
	select {
	case tr := <-tcCh:
		if tr.Value != 0x1234 || tr.Fault != 0 {
			t.Fatalf("unexpected ThermocoupleResult: %+v", tr)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for ThermocoupleResult")
	}
}

func TestShutdownEventsAndRecovery(t *testing.T) {
	dictJSON := loadTestDictionaryJSON(t)
	mock := newMockMCU(t, dictJSON, 0)
	defer mock.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	shutCh := make(chan ShutdownEvent, 1)
	statsCh := make(chan Stats, 1)

	mcu, err := Connect(ctx, mock.Transport(),
		WithRetryTimeout(50*time.Millisecond),
		WithOnShutdown(func(ev ShutdownEvent) { shutCh <- ev }),
		WithOnStats(func(st Stats) { statsCh <- st }),
	)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer mcu.Close()

	// Trigger emergency stop and verify resolved static_string_id reason
	if err := mcu.EmergencyStop(ctx); err != nil {
		t.Fatalf("EmergencyStop: %v", err)
	}

	select {
	case ev := <-shutCh:
		if ev.StaticStringID != 8 || ev.Reason != "Command request" {
			t.Fatalf("unexpected ShutdownEvent: %+v", ev)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for ShutdownEvent")
	}

	if !mcu.IsShutdown() {
		t.Fatal("expected IsShutdown() == true")
	}
	if !errors.Is(mcu.ShutdownError(), ErrShutdown) {
		t.Fatalf("expected ShutdownError to match ErrShutdown")
	}

	// Emit async stats packet
	mock.emitResponse("stats", Params{
		"count": uint32(10),
		"sum":   uint32(500),
		"sumsq": uint32(250),
	})
	select {
	case st := <-statsCh:
		if st.Count != 10 || st.Sum != 500 || st.SumSQ != 250 {
			t.Fatalf("unexpected Stats: %+v", st)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for Stats")
	}

	// Clear shutdown and verify state clears
	if err := mcu.ClearShutdown(ctx); err != nil {
		t.Fatalf("ClearShutdown: %v", err)
	}
	if mcu.IsShutdown() {
		t.Fatal("expected IsShutdown() == false after ClearShutdown")
	}
}

func TestClock32WraparoundAndConversions(t *testing.T) {
	c := newClock(nil, 168_000_000)
	c.synced = true
	c.baseTime = time.Now()
	c.baseClock = 0x00000001_ffff_ff00 // 256 ticks before 32-bit wraparound!
	c.estFreq = 168_000_000

	// 0x0000_0100 is 512 ticks AFTER 0xffff_ff00 => should unwrap to 0x00000002_0000_0100
	unwrapped := c.Clock32To64(0x00000100)
	want := uint64(0x00000002_0000_0100)
	if unwrapped != want {
		t.Fatalf("Clock32To64 wraparound: got 0x%x, want 0x%x", unwrapped, want)
	}

	if ticks := c.DurationToTicks(10 * time.Millisecond); ticks != 1_680_000 {
		t.Fatalf("DurationToTicks(10ms) = %d, want 1680000", ticks)
	}
	if dur := c.TicksToDuration(1_680_000); dur != 10*time.Millisecond {
		t.Fatalf("TicksToDuration = %v, want 10ms", dur)
	}
}

func TestConcurrentCallsRaceSafety(t *testing.T) {
	dictJSON := loadTestDictionaryJSON(t)
	mock := newMockMCU(t, dictJSON, 5)
	defer mock.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mcu, err := Connect(ctx, mock.Transport(), WithRetryTimeout(50*time.Millisecond))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer mcu.Close()

	const workers = 8
	const iters = 15
	var wg sync.WaitGroup
	errCh := make(chan error, workers*iters)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				if i%3 == 0 {
					if _, err := mcu.GetClock(ctx); err != nil {
						errCh <- err
						return
					}
				} else if i%3 == 1 {
					if _, err := mcu.GetConfig(ctx); err != nil {
						errCh <- err
						return
					}
				} else {
					payload := fmt.Sprintf("w%d-i%d", id, i)
					got, err := mcu.Ping(ctx, []byte(payload))
					if err != nil {
						errCh <- err
						return
					}
					if string(got) != payload {
						errCh <- fmt.Errorf("worker %d iter %d: ping mismatch got %q want %q", id, i, string(got), payload)
						return
					}
				}
			}
		}(w)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent call error: %v", err)
	}
}

func TestConfigBuilderIdempotencyAndMismatch(t *testing.T) {
	dictJSON := loadTestDictionaryJSON(t)
	mock := newMockMCU(t, dictJSON, 0)
	defer mock.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mcu, err := Connect(ctx, mock.Transport(), WithRetryTimeout(50*time.Millisecond))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer mcu.Close()

	cb1 := mcu.NewConfig()
	if _, err := cb1.DigitalOut(DigitalOutConfig{Pin: "PA5"}); err != nil {
		t.Fatal(err)
	}
	crc1, err := cb1.Apply(ctx)
	if err != nil {
		t.Fatalf("Apply 1: %v", err)
	}

	// Rebuilding identical config must succeed idempotently with same CRC.
	cb2 := mcu.NewConfig()
	if _, err := cb2.DigitalOut(DigitalOutConfig{Pin: "PA5"}); err != nil {
		t.Fatal(err)
	}
	crc2, err := cb2.Apply(ctx)
	if err != nil {
		t.Fatalf("Apply 2 (identical): %v", err)
	}
	if crc1 != crc2 {
		t.Fatalf("CRC mismatch: 0x%08x vs 0x%08x", crc1, crc2)
	}

	// Applying a different config without reset must return ErrAlreadyConfigured.
	cb3 := mcu.NewConfig()
	if _, err := cb3.DigitalOut(DigitalOutConfig{Pin: "PA6"}); err != nil {
		t.Fatal(err)
	}
	if _, err := cb3.Apply(ctx); !errors.Is(err, ErrAlreadyConfigured) {
		t.Fatalf("expected ErrAlreadyConfigured, got %v", err)
	}
}

func TestDisconnectClosesDone(t *testing.T) {
	dictJSON := loadTestDictionaryJSON(t)
	mock := newMockMCU(t, dictJSON, 0)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mcu, err := Connect(ctx, mock.Transport(), WithRetryTimeout(50*time.Millisecond))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer mcu.Close()

	// Simulate unexpected physical disconnect from MCU side.
	mock.Close()

	select {
	case <-mcu.Done():
	case <-time.After(time.Second):
		t.Fatal("expected mcu.Done() to close on disconnect")
	}
	if mcu.Err() == nil {
		t.Fatal("expected non-nil mcu.Err() after disconnect")
	}
}
