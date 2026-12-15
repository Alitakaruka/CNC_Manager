package klipper

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// ConfigState represents the response to the "get_config" MCU command.
type ConfigState struct {
	Configured bool
	CRC        uint32
	Shutdown   bool
	MoveCount  uint16
}

// Uptime represents the 64-bit MCU tick counter returned by "get_uptime".
type Uptime struct {
	High     uint32
	Clock    uint32
	Ticks    uint64
	Duration time.Duration
}

// Stats represents periodic MCU utilization metrics reported by the "stats" response.
type Stats struct {
	Count uint32
	Sum   uint32
	SumSQ uint32
}

// ShutdownEvent describes an asynchronous "shutdown" or "is_shutdown" notification from the MCU.
type ShutdownEvent struct {
	Clock          uint32
	StaticStringID uint16
	Reason         string
	IsInitial      bool // True when triggered by "is_shutdown" rather than live "shutdown".
}

// CommandCall represents a single command invocation for batching via SendBatch.
type CommandCall struct {
	Name   string
	Params Params
}

type ackEvent struct {
	seq   byte
	isAck bool
}

type respWaiter struct {
	id      uint64
	name    string
	hasOID  bool
	oid     uint8
	ch      chan Message
}

type subscription struct {
	id     uint64
	name   string
	hasOID bool
	oid    uint8
	fn     func(Message)
}

// MCU represents an active connection to a Klipper microcontroller.
// All exported methods are safe for concurrent use by multiple goroutines.
type MCU struct {
	tr   Transport
	opts mcuOptions

	baseCtx    context.Context
	baseCancel context.CancelFunc
	closedCh   chan struct{}
	doneCh     chan struct{}
	closeOnce  sync.Once
	wg         sync.WaitGroup

	errMu   sync.RWMutex
	connErr error

	dictMu sync.RWMutex
	dict   *Dictionary

	clock *Clock

	txMu  sync.Mutex
	txSeq byte
	ackCh chan ackEvent

	waitersMu    sync.Mutex
	nextWaiterID uint64
	waiters      map[uint64]*respWaiter

	subsMu    sync.RWMutex
	nextSubID uint64
	subs      map[uint64]*subscription
	shutSubs  map[uint64]func(ShutdownEvent)
	statSubs  map[uint64]func(Stats)
	startSubs map[uint64]func()

	eventCh chan Message

	stateMu     sync.RWMutex
	shutdown    bool
	shutdownErr *ShutdownError
	lastStats   Stats

	stopAutoSync func()
	closed       atomic.Bool
}

func newMCU(tr Transport, opts mcuOptions) *MCU {
	baseCtx, baseCancel := context.WithCancel(context.Background())
	m := &MCU{
		tr:         tr,
		opts:       opts,
		baseCtx:    baseCtx,
		baseCancel: baseCancel,
		closedCh:   make(chan struct{}),
		doneCh:     make(chan struct{}),
		dict:       BootstrapDictionary(),
		ackCh:      make(chan ackEvent, 32),
		waiters:    make(map[uint64]*respWaiter),
		subs:       make(map[uint64]*subscription),
		shutSubs:   make(map[uint64]func(ShutdownEvent)),
		statSubs:   make(map[uint64]func(Stats)),
		startSubs:  make(map[uint64]func()),
		eventCh:    make(chan Message, 256),
	}
	m.clock = newClock(m, 0)

	for _, fn := range opts.onShutdown {
		m.OnShutdown(fn)
	}
	for _, fn := range opts.onStats {
		m.OnStats(fn)
	}

	m.wg.Add(2)
	go m.readLoop()
	go m.dispatchLoop()
	return m
}

// Close shuts down background loops and closes the underlying transport.
func (m *MCU) Close() error {
	var closeErr error
	m.closeOnce.Do(func() {
		m.setConnErr(ErrClosed)
		m.closed.Store(true)
		if m.stopAutoSync != nil {
			m.stopAutoSync()
		}
		m.baseCancel()
		close(m.closedCh)
		closeErr = m.tr.Close()
		m.wg.Wait()
	})
	return closeErr
}

// Done returns a channel that is closed when the underlying transport disconnects
// or Close is called.
func (m *MCU) Done() <-chan struct{} {
	return m.doneCh
}

// Err returns the error that caused Done to close (ErrClosed on normal Close),
// or nil while the connection is active.
func (m *MCU) Err() error {
	m.errMu.RLock()
	defer m.errMu.RUnlock()
	return m.connErr
}

func (m *MCU) setConnErr(err error) {
	m.errMu.Lock()
	if m.connErr == nil {
		m.connErr = err
	}
	m.errMu.Unlock()
}

// Dictionary returns the currently loaded MCU dictionary (bootstrap before Identify).
func (m *MCU) Dictionary() *Dictionary {
	m.dictMu.RLock()
	defer m.dictMu.RUnlock()
	return m.dict
}

// Info returns the parsed MCU hardware identity and configuration constants.
func (m *MCU) Info() MCUInfo {
	return m.Dictionary().Info
}

// Clock returns the MCU hardware clock synchronizer and tick converter.
func (m *MCU) Clock() *Clock {
	return m.clock
}

// IsShutdown reports whether the MCU has reported a shutdown condition.
func (m *MCU) IsShutdown() bool {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	return m.shutdown
}

// ShutdownError returns the last reported ShutdownError, or nil if not shutdown.
func (m *MCU) ShutdownError() *ShutdownError {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	if m.shutdownErr == nil {
		return nil
	}
	cp := *m.shutdownErr
	return &cp
}

// LastStats returns the most recently received MCU stats message.
func (m *MCU) LastStats() Stats {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	return m.lastStats
}

// HasCommand reports whether the connected MCU firmware supports the named command.
func (m *MCU) HasCommand(name string) bool {
	_, ok := m.Dictionary().Command(name)
	return ok
}

// HasResponse reports whether the connected MCU firmware defines the named response.
func (m *MCU) HasResponse(name string) bool {
	_, ok := m.Dictionary().Response(name)
	return ok
}

// ResolvePin resolves a symbolic pin name (e.g. "PA5") via the MCU dictionary.
func (m *MCU) ResolvePin(pin string) (uint32, error) {
	return m.Dictionary().ResolvePin(pin)
}

// PinName resolves a numeric MCU pin ID back to its symbolic name.
func (m *MCU) PinName(id uint32) (string, bool) {
	return m.Dictionary().PinName(id)
}

func (m *MCU) logf(format string, args ...any) {
	if m.opts.logger != nil {
		m.opts.logger.Printf(format, args...)
	}
}

func (m *MCU) readLoop() {
	defer m.wg.Done()
	defer close(m.doneCh)

	var decoder FrameDecoder
	buf := make([]byte, 256)
	consecutiveErrs := 0

	for {
		if m.closed.Load() {
			return
		}
		n, err := m.tr.Read(buf)
		if n > 0 {
			consecutiveErrs = 0
			decoder.Feed(buf[:n])
			for {
				frame, ok := decoder.Next()
				if !ok {
					break
				}
				m.handleFrame(frame)
			}
		}
		if err != nil {
			if m.closed.Load() {
				return
			}
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) {
				m.setConnErr(err)
				return
			}
			consecutiveErrs++
			m.logf("klipper: read error (%d): %v", consecutiveErrs, err)
			if consecutiveErrs >= 5 {
				m.setConnErr(err)
				return
			}
			select {
			case <-m.closedCh:
				return
			case <-time.After(10 * time.Millisecond):
			}
		} else {
			consecutiveErrs = 0
		}
	}
}

func (m *MCU) handleFrame(frame Frame) {
	if frame.IsAck() {
		m.notifyAck(ackEvent{seq: frame.Seq, isAck: true})
		return
	}

	dict := m.Dictionary()
	msgs, err := dict.DecodeResponses(frame.Payload)
	if err != nil && !errors.Is(err, ErrUnknownResponse) {
		m.logf("klipper: decode frame payload error: %v", err)
	}

	for _, msg := range msgs {
		m.handleMessage(msg)
	}
	// Deliver sequence update after waiters receive their messages so that a Call
	// waking up from ACK immediately sees the response already buffered.
	m.notifyAck(ackEvent{seq: frame.Seq, isAck: false})
}

func (m *MCU) notifyAck(ev ackEvent) {
	select {
	case m.ackCh <- ev:
	default:
		// Drop oldest stale ACK if channel is full.
		select {
		case <-m.ackCh:
		default:
		}
		select {
		case m.ackCh <- ev:
		default:
		}
	}
}

func (m *MCU) handleMessage(msg Message) {
	switch msg.Name {
	case "shutdown", "is_shutdown":
		id := msg.Uint16("static_string_id")
		clk := msg.Uint32("clock")
		reason := m.Dictionary().StaticString(id)
		m.stateMu.Lock()
		m.shutdown = true
		m.shutdownErr = &ShutdownError{
			Clock:          clk,
			StaticStringID: id,
			Reason:         reason,
		}
		m.stateMu.Unlock()
	case "starting":
		m.stateMu.Lock()
		m.shutdown = false
		m.shutdownErr = nil
		m.stateMu.Unlock()
	case "stats":
		st := Stats{
			Count: msg.Uint32("count"),
			Sum:   msg.Uint32("sum"),
			SumSQ: msg.Uint32("sumsq"),
		}
		m.stateMu.Lock()
		m.lastStats = st
		m.stateMu.Unlock()
	}

	// Deliver to any matching synchronous Call waiters first.
	m.deliverWaiters(msg)

	// Queue for asynchronous subscriber callbacks.
	select {
	case m.eventCh <- msg:
	default:
		m.logf("klipper: event queue full, dropping async %q", msg.Name)
	}
}

func (m *MCU) deliverWaiters(msg Message) {
	msgOID, hasMsgOID := msg.OID()
	m.waitersMu.Lock()
	defer m.waitersMu.Unlock()

	var bestID uint64
	var best *respWaiter
	for id, w := range m.waiters {
		if w.name != msg.Name {
			continue
		}
		if w.hasOID && (!hasMsgOID || msgOID != w.oid) {
			continue
		}
		if best == nil || id < bestID {
			bestID = id
			best = w
		}
	}
	if best != nil {
		select {
		case best.ch <- msg:
			delete(m.waiters, bestID)
		default:
		}
	}
}

func (m *MCU) dispatchLoop() {
	defer m.wg.Done()
	for {
		select {
		case <-m.closedCh:
			return
		case msg := <-m.eventCh:
			m.dispatchMessage(msg)
		}
	}
}

func (m *MCU) dispatchMessage(msg Message) {
	msgOID, hasMsgOID := msg.OID()

	// Snapshot callbacks under read lock so callbacks can safely subscribe/unsubscribe.
	m.subsMu.RLock()
	var matched []func(Message)
	for _, s := range m.subs {
		if s.name != "" && s.name != msg.Name {
			continue
		}
		if s.hasOID && (!hasMsgOID || msgOID != s.oid) {
			continue
		}
		matched = append(matched, s.fn)
	}

	var shutFns []func(ShutdownEvent)
	var statFns []func(Stats)
	var startFns []func()
	switch msg.Name {
	case "shutdown", "is_shutdown":
		for _, fn := range m.shutSubs {
			shutFns = append(shutFns, fn)
		}
	case "stats":
		for _, fn := range m.statSubs {
			statFns = append(statFns, fn)
		}
	case "starting":
		for _, fn := range m.startSubs {
			startFns = append(startFns, fn)
		}
	}
	m.subsMu.RUnlock()

	for _, fn := range matched {
		fn(msg)
	}
	if len(shutFns) > 0 {
		id := msg.Uint16("static_string_id")
		ev := ShutdownEvent{
			Clock:          msg.Uint32("clock"),
			StaticStringID: id,
			Reason:         m.Dictionary().StaticString(id),
			IsInitial:      msg.Name == "is_shutdown",
		}
		for _, fn := range shutFns {
			fn(ev)
		}
	}
	if len(statFns) > 0 {
		st := Stats{
			Count: msg.Uint32("count"),
			Sum:   msg.Uint32("sum"),
			SumSQ: msg.Uint32("sumsq"),
		}
		for _, fn := range statFns {
			fn(st)
		}
	}
	if len(startFns) > 0 {
		for _, fn := range startFns {
			fn()
		}
	}
}

func (m *MCU) syncSequence(ctx context.Context) error {
	m.txMu.Lock()
	defer m.txMu.Unlock()

	if r, ok := m.tr.(InputResetter); ok {
		_ = r.ResetInputBuffer()
	}

	syncCtx, cancel := m.ensureDeadline(ctx, 2*time.Second)
	defer cancel()

	for attempt := 0; attempt < m.opts.retries; attempt++ {
		if m.closed.Load() {
			return ErrClosed
		}
		if err := syncCtx.Err(); err != nil {
			return err
		}
		m.drainAcks()
		frame, _ := EncodeFrame(m.txSeq, nil)
		wire := make([]byte, 0, len(frame)+1)
		wire = append(wire, MsgSync)
		wire = append(wire, frame...)
		if _, err := m.tr.Write(wire); err != nil {
			return fmt.Errorf("klipper: write sync frame: %w", err)
		}

		timer := time.NewTimer(m.opts.retryTimeout)
		for {
			select {
			case <-m.closedCh:
				timer.Stop()
				return ErrClosed
			case <-syncCtx.Done():
				timer.Stop()
				return fmt.Errorf("%w: %v", ErrSyncFailed, syncCtx.Err())
			case <-timer.C:
				goto nextAttempt
			case ev := <-m.ackCh:
				m.txSeq = ev.seq
				if ev.isAck {
					timer.Stop()
					return nil
				}
			}
		}
	nextAttempt:
	}
	return ErrSyncFailed
}

func (m *MCU) drainAcks() {
	for {
		select {
		case <-m.ackCh:
		default:
			return
		}
	}
}

func (m *MCU) ensureDeadline(ctx context.Context, fallback time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	if fallback <= 0 {
		fallback = m.opts.callTimeout
	}
	return context.WithTimeout(ctx, fallback)
}

func (m *MCU) sendPayloadReliable(ctx context.Context, payload []byte) error {
	m.txMu.Lock()
	defer m.txMu.Unlock()
	return m.sendPayloadReliableLocked(ctx, payload)
}

func (m *MCU) sendPayloadReliableLocked(ctx context.Context, payload []byte) error {
	if m.closed.Load() {
		return ErrClosed
	}
	if len(payload) > MaxPayload {
		return fmt.Errorf("%w: %d > %d", ErrMessageTooLarge, len(payload), MaxPayload)
	}

	txCtx, cancel := m.ensureDeadline(ctx, m.opts.callTimeout)
	defer cancel()

	for attempt := 0; attempt < m.opts.retries; attempt++ {
		if m.closed.Load() {
			return ErrClosed
		}
		if err := txCtx.Err(); err != nil {
			return err
		}

		sendSeq := m.txSeq
		expectedNext := (sendSeq + 1) & MsgSeqMask
		frame, err := EncodeFrame(sendSeq, payload)
		if err != nil {
			return err
		}

		m.drainAcks()
		if attempt > 0 {
			wire := make([]byte, 0, len(frame)+1)
			wire = append(wire, MsgSync)
			wire = append(wire, frame...)
			_, err = m.tr.Write(wire)
		} else {
			_, err = m.tr.Write(frame)
		}
		if err != nil {
			return fmt.Errorf("klipper: write frame: %w", err)
		}

		timer := time.NewTimer(m.opts.retryTimeout)
		for {
			select {
			case <-m.closedCh:
				timer.Stop()
				return ErrClosed
			case <-m.doneCh:
				timer.Stop()
				if err := m.Err(); err != nil {
					return err
				}
				return ErrClosed
			case <-txCtx.Done():
				timer.Stop()
				return txCtx.Err()
			case <-timer.C:
				goto retry
			case ev := <-m.ackCh:
				if ev.seq == expectedNext {
					m.txSeq = expectedNext
					timer.Stop()
					return nil
				}
				if ev.isAck {
					// MCU rejected or missed our packet (NAK) or sequence shifted; resync and retry.
					m.txSeq = ev.seq
					timer.Stop()
					goto retry
				}
				// Unsolicited async response carrying old seq before MCU processed our frame: keep waiting.
			}
		}
	retry:
	}
	return fmt.Errorf("%w: no ACK after %d attempts", ErrTimeout, m.opts.retries)
}

func (m *MCU) sendPayloadNoAck(payload []byte) error {
	if m.closed.Load() {
		return ErrClosed
	}
	m.txMu.Lock()
	defer m.txMu.Unlock()

	frame, err := EncodeFrame(m.txSeq, payload)
	if err != nil {
		return err
	}
	if _, err := m.tr.Write(frame); err != nil {
		return fmt.Errorf("klipper: write frame: %w", err)
	}
	m.txSeq = (m.txSeq + 1) & MsgSeqMask
	return nil
}

func (m *MCU) addWaiter(name string, hasOID bool, oid uint8) *respWaiter {
	w := &respWaiter{
		name:   name,
		hasOID: hasOID,
		oid:    oid,
		ch:     make(chan Message, 1),
	}
	m.waitersMu.Lock()
	m.nextWaiterID++
	w.id = m.nextWaiterID
	m.waiters[w.id] = w
	m.waitersMu.Unlock()
	return w
}

func (m *MCU) removeWaiter(w *respWaiter) {
	m.waitersMu.Lock()
	delete(m.waiters, w.id)
	m.waitersMu.Unlock()
}

// Send encodes and reliably transmits a named command to the MCU, waiting for wire-level ACK.
func (m *MCU) Send(ctx context.Context, cmd string, params Params) error {
	payload, err := m.Dictionary().EncodeCommand(cmd, params)
	if err != nil {
		return err
	}
	return m.sendPayloadReliable(ctx, payload)
}

// SendNoAck encodes and writes a named command without waiting for an ACK
// (useful for commands such as "reset" that immediately reboot the MCU).
func (m *MCU) SendNoAck(cmd string, params Params) error {
	payload, err := m.Dictionary().EncodeCommand(cmd, params)
	if err != nil {
		return err
	}
	return m.sendPayloadNoAck(payload)
}

// SendBatch packs multiple commands into minimal 64-byte Klipper frames and transmits
// each frame reliably in order.
func (m *MCU) SendBatch(ctx context.Context, cmds []CommandCall) error {
	if len(cmds) == 0 {
		return nil
	}
	dict := m.Dictionary()
	var buf []byte
	for _, c := range cmds {
		encoded, err := dict.EncodeCommand(c.Name, c.Params)
		if err != nil {
			return err
		}
		if len(buf)+len(encoded) > MaxPayload {
			if err := m.sendPayloadReliable(ctx, buf); err != nil {
				return err
			}
			buf = buf[:0]
		}
		buf = append(buf, encoded...)
	}
	if len(buf) > 0 {
		return m.sendPayloadReliable(ctx, buf)
	}
	return nil
}

// Call sends a command and waits for the matching named response from the MCU.
func (m *MCU) Call(ctx context.Context, cmd, resp string, params Params) (Message, error) {
	return m.callInternal(ctx, cmd, resp, false, 0, params)
}

// CallOID sends a command and waits for the matching named response carrying the specified OID.
func (m *MCU) CallOID(ctx context.Context, cmd, resp string, oid uint8, params Params) (Message, error) {
	return m.callInternal(ctx, cmd, resp, true, oid, params)
}

func (m *MCU) callInternal(ctx context.Context, cmd, resp string, hasOID bool, oid uint8, params Params) (Message, error) {
	dict := m.Dictionary()
	if _, ok := dict.Response(resp); !ok {
		return Message{}, fmt.Errorf("%w: %q", ErrUnknownResponse, resp)
	}
	payload, err := dict.EncodeCommand(cmd, params)
	if err != nil {
		return Message{}, err
	}

	callCtx, cancel := m.ensureDeadline(ctx, m.opts.callTimeout)
	defer cancel()

	// Register waiter under txMu so waiter FIFO order matches wire transmission order.
	m.txMu.Lock()
	w := m.addWaiter(resp, hasOID, oid)
	err = m.sendPayloadReliableLocked(callCtx, payload)
	m.txMu.Unlock()
	defer m.removeWaiter(w)
	if err != nil {
		return Message{}, err
	}

	select {
	case msg := <-w.ch:
		return msg, nil
	case <-m.closedCh:
		return Message{}, ErrClosed
	case <-m.doneCh:
		if err := m.Err(); err != nil {
			return Message{}, err
		}
		return Message{}, ErrClosed
	case <-callCtx.Done():
		return Message{}, fmt.Errorf("%w: waiting for %q (cmd %q): %v", ErrTimeout, resp, cmd, callCtx.Err())
	}
}

// OnResponse registers an asynchronous callback for all MCU responses with the given name.
// Pass an empty string "" to receive every decoded response.
// Returns an unsubscribe function.
func (m *MCU) OnResponse(respName string, fn func(Message)) func() {
	if fn == nil {
		return func() {}
	}
	m.subsMu.Lock()
	m.nextSubID++
	id := m.nextSubID
	m.subs[id] = &subscription{id: id, name: respName, fn: fn}
	m.subsMu.Unlock()
	return func() {
		m.subsMu.Lock()
		delete(m.subs, id)
		m.subsMu.Unlock()
	}
}

// OnResponseOID registers an asynchronous callback for MCU responses matching both name and oid.
// Returns an unsubscribe function.
func (m *MCU) OnResponseOID(respName string, oid uint8, fn func(Message)) func() {
	if fn == nil {
		return func() {}
	}
	m.subsMu.Lock()
	m.nextSubID++
	id := m.nextSubID
	m.subs[id] = &subscription{id: id, name: respName, hasOID: true, oid: oid, fn: fn}
	m.subsMu.Unlock()
	return func() {
		m.subsMu.Lock()
		delete(m.subs, id)
		m.subsMu.Unlock()
	}
}

// OnShutdown registers a callback invoked on "shutdown" or "is_shutdown" notifications.
func (m *MCU) OnShutdown(fn func(ShutdownEvent)) func() {
	if fn == nil {
		return func() {}
	}
	m.subsMu.Lock()
	m.nextSubID++
	id := m.nextSubID
	m.shutSubs[id] = fn
	m.subsMu.Unlock()
	return func() {
		m.subsMu.Lock()
		delete(m.shutSubs, id)
		m.subsMu.Unlock()
	}
}

// OnStats registers a callback invoked on periodic MCU "stats" notifications.
func (m *MCU) OnStats(fn func(Stats)) func() {
	if fn == nil {
		return func() {}
	}
	m.subsMu.Lock()
	m.nextSubID++
	id := m.nextSubID
	m.statSubs[id] = fn
	m.subsMu.Unlock()
	return func() {
		m.subsMu.Lock()
		delete(m.statSubs, id)
		m.subsMu.Unlock()
	}
}

// OnStarting registers a callback invoked when the MCU emits a "starting" message (after boot/reset).
func (m *MCU) OnStarting(fn func()) func() {
	if fn == nil {
		return func() {}
	}
	m.subsMu.Lock()
	m.nextSubID++
	id := m.nextSubID
	m.startSubs[id] = fn
	m.subsMu.Unlock()
	return func() {
		m.subsMu.Lock()
		delete(m.startSubs, id)
		m.subsMu.Unlock()
	}
}

// Identify downloads the zlib-compressed data dictionary from the MCU using the fixed
// "identify" protocol command, parses it, installs it on the MCU, and returns it.
func (m *MCU) Identify(ctx context.Context) (*Dictionary, error) {
	idCtx, cancel := m.ensureDeadline(ctx, 10*time.Second)
	defer cancel()

	chunkSize := uint8(m.opts.identifyChunkSize)
	var compressed []byte

	for {
		var chunk []byte
		var gotChunk bool
		for attempt := 0; attempt < m.opts.retries; attempt++ {
			reqCtx, reqCancel := context.WithTimeout(idCtx, 500*time.Millisecond)
			msg, err := m.Call(reqCtx, "identify", "identify_response", Params{
				"offset": uint32(len(compressed)),
				"count":  chunkSize,
			})
			reqCancel()
			if err != nil {
				if idCtx.Err() != nil {
					return nil, fmt.Errorf("klipper: identify at offset %d: %w", len(compressed), idCtx.Err())
				}
				continue
			}
			if int(msg.Uint32("offset")) != len(compressed) {
				continue
			}
			chunk = msg.Bytes("data")
			gotChunk = true
			break
		}
		if !gotChunk {
			return nil, fmt.Errorf("klipper: identify failed at offset %d: %w", len(compressed), ErrTimeout)
		}
		if len(chunk) == 0 {
			break
		}
		compressed = append(compressed, chunk...)
	}

	zr, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, fmt.Errorf("klipper: decompress identify dictionary: %w", err)
	}
	defer zr.Close()
	rawJSON, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("klipper: read decompressed dictionary: %w", err)
	}

	dict, err := ParseDictionary(rawJSON)
	if err != nil {
		return nil, err
	}

	m.dictMu.Lock()
	m.dict = dict
	m.dictMu.Unlock()

	if dict.Info.ClockFreq > 0 {
		m.clock.setFreq(dict.Info.ClockFreq)
	}
	return dict, nil
}

// GetConfig queries the MCU configuration and shutdown state.
func (m *MCU) GetConfig(ctx context.Context) (ConfigState, error) {
	msg, err := m.Call(ctx, "get_config", "config", nil)
	if err != nil {
		return ConfigState{}, err
	}
	st := ConfigState{
		Configured: msg.Bool("is_config"),
		CRC:        msg.Uint32("crc"),
		Shutdown:   msg.Bool("is_shutdown"),
		MoveCount:  msg.Uint16("move_count"),
	}
	m.stateMu.Lock()
	m.shutdown = st.Shutdown
	if !st.Shutdown {
		m.shutdownErr = nil
	}
	m.stateMu.Unlock()
	return st, nil
}

// GetClock queries the MCU's current 32-bit hardware clock tick counter.
func (m *MCU) GetClock(ctx context.Context) (uint32, error) {
	msg, err := m.Call(ctx, "get_clock", "clock", nil)
	if err != nil {
		return 0, err
	}
	return msg.Uint32("clock"), nil
}

// GetUptime queries the MCU's 64-bit monotonic tick counter since boot.
func (m *MCU) GetUptime(ctx context.Context) (Uptime, error) {
	msg, err := m.Call(ctx, "get_uptime", "uptime", nil)
	if err != nil {
		return Uptime{}, err
	}
	high := msg.Uint32("high")
	clk := msg.Uint32("clock")
	ticks := uint64(high)<<32 | uint64(clk)
	return Uptime{
		High:     high,
		Clock:    clk,
		Ticks:    ticks,
		Duration: m.clock.TicksToDuration(ticks),
	}, nil
}

// AllocateOIDs allocates count object IDs (0 .. count-1) on the MCU prior to configuration.
func (m *MCU) AllocateOIDs(ctx context.Context, count uint8) error {
	return m.Send(ctx, "allocate_oids", Params{"count": count})
}

// FinalizeConfig locks the MCU configuration with the given CRC32 and transitions
// the MCU into active runtime mode.
func (m *MCU) FinalizeConfig(ctx context.Context, crc uint32) error {
	return m.Send(ctx, "finalize_config", Params{"crc": crc})
}

// EmergencyStop immediately commands the MCU into shutdown state, turning all
// configured outputs to their safe default values.
func (m *MCU) EmergencyStop(ctx context.Context) error {
	return m.Send(ctx, "emergency_stop", nil)
}

// ClearShutdown clears the MCU's shutdown flag so it can resume operation or be reconfigured.
func (m *MCU) ClearShutdown(ctx context.Context) error {
	if err := m.Send(ctx, "clear_shutdown", nil); err != nil {
		return err
	}
	m.stateMu.Lock()
	m.shutdown = false
	m.shutdownErr = nil
	m.stateMu.Unlock()
	return nil
}

// Reset instructs the MCU to perform a hardware reset.
// Note that on native USB-CDC MCUs, a reset may disconnect the serial device.
func (m *MCU) Reset(ctx context.Context) error {
	if !m.HasCommand("reset") {
		return fmt.Errorf("%w: reset", ErrUnsupported)
	}
	return m.SendNoAck("reset", nil)
}

// ConfigReset resets an MCU's runtime configuration while it is in shutdown state
// (supported on MCUs that expose "config_reset" instead of or alongside "reset").
func (m *MCU) ConfigReset(ctx context.Context) error {
	if !m.HasCommand("config_reset") {
		return fmt.Errorf("%w: config_reset", ErrUnsupported)
	}
	return m.Send(ctx, "config_reset", nil)
}

// Ping sends a debug_ping payload to the MCU and returns the echoed pong bytes.
func (m *MCU) Ping(ctx context.Context, data []byte) ([]byte, error) {
	if !m.HasCommand("debug_ping") {
		return nil, fmt.Errorf("%w: debug_ping", ErrUnsupported)
	}
	msg, err := m.Call(ctx, "debug_ping", "pong", Params{"data": data})
	if err != nil {
		return nil, err
	}
	return msg.Bytes("data"), nil
}

// DebugNop sends a no-op debug command to test link health.
func (m *MCU) DebugNop(ctx context.Context) error {
	if !m.HasCommand("debug_nop") {
		return fmt.Errorf("%w: debug_nop", ErrUnsupported)
	}
	return m.Send(ctx, "debug_nop", nil)
}

// DebugRead reads a memory-mapped register on the MCU (order: 0=8-bit, 1=16-bit, 2=32-bit).
func (m *MCU) DebugRead(ctx context.Context, order uint8, addr uint32) (uint32, error) {
	if !m.HasCommand("debug_read") {
		return 0, fmt.Errorf("%w: debug_read", ErrUnsupported)
	}
	msg, err := m.Call(ctx, "debug_read", "debug_result", Params{
		"order": order,
		"addr":  addr,
	})
	if err != nil {
		return 0, err
	}
	return msg.Uint32("val"), nil
}

// DebugWrite writes a memory-mapped register on the MCU (order: 0=8-bit, 1=16-bit, 2=32-bit).
func (m *MCU) DebugWrite(ctx context.Context, order uint8, addr, val uint32) error {
	if !m.HasCommand("debug_write") {
		return fmt.Errorf("%w: debug_write", ErrUnsupported)
	}
	return m.Send(ctx, "debug_write", Params{
		"order": order,
		"addr":  addr,
		"val":   val,
	})
}

// SetDigitalOut immediately sets a digital output pin without requiring prior OID configuration.
// pin may be a symbolic pin name (e.g. "PA5") or numeric pin ID.
func (m *MCU) SetDigitalOut(ctx context.Context, pin any, value bool) error {
	return m.Send(ctx, "set_digital_out", Params{
		"pin":   pin,
		"value": value,
	})
}

// SetPWMOut immediately configures and sets a hardware PWM pin without prior OID configuration.
// pin may be a symbolic pin name (e.g. "PB0") or numeric pin ID.
func (m *MCU) SetPWMOut(ctx context.Context, pin any, cycleTicks uint32, value uint16) error {
	if !m.HasCommand("set_pwm_out") {
		return fmt.Errorf("%w: set_pwm_out", ErrUnsupported)
	}
	return m.Send(ctx, "set_pwm_out", Params{
		"pin":         pin,
		"cycle_ticks": cycleTicks,
		"value":       value,
	})
}

// NewConfig creates a declarative ConfigBuilder for allocating OIDs, configuring
// peripherals, computing the configuration CRC32, and finalizing the MCU.
func (m *MCU) NewConfig() *ConfigBuilder {
	return newConfigBuilder(m)
}
