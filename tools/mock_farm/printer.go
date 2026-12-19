package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

type PrinterConfig struct {
	ID              string
	Name            string
	Host            string
	Port            int
	Profile         FirmwareProfile
	TelemetryPeriod time.Duration
	SimulateJobs    bool
	EmitLogs        bool
	ChurnInterval   time.Duration
	CommandDelay    time.Duration
}

type VirtualPrinter struct {
	id       string
	name     string
	address  string
	protocol ProtocolHandler
	cfg      PrinterConfig
	metrics  *Metrics

	listener net.Listener

	mu           sync.Mutex
	connected    bool
	printing     bool
	paused       bool
	relativeMode bool
	sdUploading  bool
	sdTotalBytes int64
	progress     float32
	nozzleTemp   float32
	nozzleTarget float32
	bedTemp      float32
	bedTarget    float32
	fanSpeed     uint8
	x, y, z, e   float32
	angle        float64

	txMessages atomic.Int64
	rxMessages atomic.Int64
}

func NewVirtualPrinter(cfg PrinterConfig, metrics *Metrics) *VirtualPrinter {
	rng := rand.New(rand.NewSource(time.Now().UnixNano() + int64(cfg.Port)))
	p := &VirtualPrinter{
		id:           cfg.ID,
		name:         cfg.Name,
		address:      fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
		protocol:     newProtocolHandler(cfg.Profile),
		cfg:          cfg,
		metrics:      metrics,
		sdTotalBytes: 250000,
		nozzleTemp:   24 + rng.Float32()*3,
		bedTemp:      23 + rng.Float32()*2,
		angle:        rng.Float64() * 2 * math.Pi,
	}

	if cfg.SimulateJobs {
		p.printing = true
		p.progress = rng.Float32() * 65
		p.nozzleTarget = 205 + float32(rng.Intn(15))
		p.nozzleTemp = p.nozzleTarget - rng.Float32()*5
		p.bedTarget = 60
		p.bedTemp = 58 + rng.Float32()*2
		p.fanSpeed = uint8(160 + rng.Intn(95))
	}

	return p
}

func (p *VirtualPrinter) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", p.address)
	if err != nil {
		return fmt.Errorf("listen %s (%s): %w", p.address, p.name, err)
	}
	p.address = ln.Addr().String()
	p.listener = ln
	p.metrics.totalPrinters.Add(1)

	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	go p.acceptLoop(ctx, ln)
	return nil
}

func (p *VirtualPrinter) Address() string {
	return p.address
}

func (p *VirtualPrinter) Name() string {
	return p.name
}

func (p *VirtualPrinter) Firmware() FirmwareProfile {
	return p.protocol.Name()
}

func (p *VirtualPrinter) Snapshot() PrinterSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PrinterSnapshot{
		Name:       p.name,
		Firmware:   string(p.protocol.Name()),
		Address:    p.address,
		Connected:  p.connected,
		Printing:   p.printing,
		Progress:   p.progress,
		NozzleTemp: p.nozzleTemp,
		BedTemp:    p.bedTemp,
		TxMessages: p.txMessages.Load(),
		RxMessages: p.rxMessages.Load(),
	}
}

func (p *VirtualPrinter) acceptLoop(ctx context.Context, ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			p.metrics.tcpErrors.Add(1)
			continue
		}

		go p.serveConn(ctx, conn)
	}
}

func (p *VirtualPrinter) serveConn(parentCtx context.Context, conn net.Conn) {
	connCtx, cancel := context.WithCancel(parentCtx)
	defer cancel()
	defer conn.Close()

	p.metrics.totalTCPAccepts.Add(1)
	p.metrics.activeTCPConns.Add(1)
	p.setConnected(true)
	defer func() {
		p.setConnected(false)
		p.metrics.activeTCPConns.Add(-1)
		p.metrics.totalDisconnects.Add(1)
	}()

	var writeMu sync.Mutex
	sendFrames := func(frames [][]byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		for _, frame := range frames {
			if len(frame) == 0 {
				continue
			}
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			n, err := conn.Write(frame)
			if err != nil {
				p.metrics.tcpErrors.Add(1)
				return err
			}
			p.txMessages.Add(1)
			p.metrics.txMessages.Add(1)
			p.metrics.txBytes.Add(int64(n))
		}
		return nil
	}

	// Send initial handshake banner immediately on accept
	if err := sendFrames(p.protocol.Banner(p)); err != nil {
		return
	}

	// Telemetry & physical simulation goroutine
	go func() {
		period := p.cfg.TelemetryPeriod
		if period <= 0 {
			period = time.Second
		}
		ticker := time.NewTicker(period)
		defer ticker.Stop()

		var churnTimer *time.Timer
		var churnCh <-chan time.Time
		if p.cfg.ChurnInterval > 0 {
			jitter := time.Duration(rand.Int63n(int64(p.cfg.ChurnInterval)))
			churnTimer = time.NewTimer(p.cfg.ChurnInterval/2 + jitter)
			churnCh = churnTimer.C
			defer churnTimer.Stop()
		}

		var tick int64
		for {
			select {
			case <-connCtx.Done():
				return
			case <-churnCh:
				_ = conn.Close()
				cancel()
				return
			case <-ticker.C:
				tick++
				p.stepSimulation()
				frames := p.protocol.TelemetryTick(p, tick, p.cfg.EmitLogs)
				if err := sendFrames(frames); err != nil {
					cancel()
					return
				}
			}
		}
	}()

	// Close connection if parent context ends
	go func() {
		<-connCtx.Done()
		_ = conn.Close()
	}()

	// Command read loop
	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if err != io.EOF && connCtx.Err() == nil && !errors.Is(err, net.ErrClosed) {
				p.metrics.tcpErrors.Add(1)
			}
			return
		}

		start := time.Now()
		p.rxMessages.Add(1)
		p.metrics.rxMessages.Add(1)
		p.metrics.rxBytes.Add(int64(len(line)))

		if p.cfg.CommandDelay > 0 {
			time.Sleep(p.cfg.CommandDelay)
		}

		responses := p.protocol.HandleCommand(p, line)
		if err := sendFrames(responses); err != nil {
			return
		}
		p.metrics.cmdLatency.Record(time.Since(start))
	}
}

func (p *VirtualPrinter) setConnected(v bool) {
	p.mu.Lock()
	p.connected = v
	p.mu.Unlock()
}

func (p *VirtualPrinter) stepSimulation() {
	p.mu.Lock()
	defer p.mu.Unlock()

	jitter := (rand.Float32() - 0.5) * 0.6

	// Move temperatures smoothly toward target (or ambient 24C if target=0)
	nozzleGoal := p.nozzleTarget
	if nozzleGoal <= 0 {
		nozzleGoal = 24
	}
	p.nozzleTemp = approachTemp(p.nozzleTemp, nozzleGoal, 3.5) + jitter

	bedGoal := p.bedTarget
	if bedGoal <= 0 {
		bedGoal = 23
	}
	p.bedTemp = approachTemp(p.bedTemp, bedGoal, 1.5) + jitter*0.5

	// Simulate printing movement and progress
	if p.printing && !p.paused {
		p.angle += 0.35
		radius := 40.0 + 25.0*math.Sin(p.angle*0.2)
		p.x = float32(125.0 + radius*math.Cos(p.angle))
		p.y = float32(125.0 + radius*math.Sin(p.angle))
		p.e += 0.45

		p.progress += 0.4 + rand.Float32()*0.4
		if p.progress >= 100 {
			if p.cfg.SimulateJobs {
				p.progress = 0
				p.z = 0.2
			} else {
				p.progress = 100
				p.printing = false
			}
		} else {
			p.z = float32(0.2 + float64(p.progress)*0.8)
		}
	}
}

func approachTemp(current, target, maxStep float32) float32 {
	diff := target - current
	if diff > maxStep {
		return current + maxStep
	}
	if diff < -maxStep {
		return current - maxStep
	}
	return target
}
