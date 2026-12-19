package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type wsEnvelope struct {
	Type    string          `json:"type"`
	ReqId   string          `json:"reqId,omitempty"`
	Message string          `json:"message,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type managerMachineDTO struct {
	CNCName          string `json:"CNCName"`
	UniqueKey        string `json:"uniqueKey"`
	ConnectionString string `json:"connectionString"`
	Flags            struct {
		Connected bool `json:"Connected"`
	} `json:"Flags"`
}

type wsResponse struct {
	ok  bool
	err error
}

type ManagerDriver struct {
	wsURL   string
	metrics *Metrics

	conn    *websocket.Conn
	writeMu sync.Mutex

	loopCtx    context.Context
	loopCancel context.CancelFunc

	reqSeq    atomic.Int64
	pendingMu sync.Mutex
	pending   map[string]chan wsResponse

	machinesMu   sync.RWMutex
	machinesByCs map[string]managerMachineDTO
	machinesCh   chan struct{}

	keysMu         sync.Mutex
	registeredKeys map[string]struct{}
}

func NewManagerDriver(wsURL string, metrics *Metrics) *ManagerDriver {
	return &ManagerDriver{
		wsURL:          wsURL,
		metrics:        metrics,
		pending:        make(map[string]chan wsResponse),
		machinesByCs:   make(map[string]managerMachineDTO),
		machinesCh:     make(chan struct{}, 1),
		registeredKeys: make(map[string]struct{}),
	}
}

func (d *ManagerDriver) Connect(ctx context.Context) error {
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.DialContext(ctx, d.wsURL, nil)
	if err != nil {
		return fmt.Errorf("dial manager ws %s: %w", d.wsURL, err)
	}
	d.conn = conn
	d.loopCtx, d.loopCancel = context.WithCancel(context.Background())

	go d.readLoop(d.loopCtx)
	return nil
}

func (d *ManagerDriver) Close() {
	if d.loopCancel != nil {
		d.loopCancel()
	}
	if d.conn != nil {
		_ = d.conn.Close()
	}
}

func (d *ManagerDriver) readLoop(ctx context.Context) {
	defer func() {
		d.pendingMu.Lock()
		for id, ch := range d.pending {
			ch <- wsResponse{err: errors.New("websocket closed")}
			delete(d.pending, id)
		}
		d.pendingMu.Unlock()
	}()

	for {
		_, raw, err := d.conn.ReadMessage()
		if err != nil {
			return
		}
		if ctx.Err() != nil {
			return
		}

		var env wsEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}

		switch env.Type {
		case "ack":
			d.resolvePending(env.ReqId, wsResponse{ok: true})
		case "error":
			msg := env.Message
			if msg == "" {
				msg = "ws error"
			}
			d.resolvePending(env.ReqId, wsResponse{err: errors.New(msg)})
		case "printers":
			d.metrics.wsBroadcastsRecv.Add(1)
			d.metrics.wsPrintersFrames.Add(1)
			d.ingestPrinters(env.Data)
		case "log":
			d.metrics.wsBroadcastsRecv.Add(1)
			d.metrics.wsLogFrames.Add(1)
		default:
			d.metrics.wsBroadcastsRecv.Add(1)
		}
	}
}

func (d *ManagerDriver) resolvePending(reqId string, resp wsResponse) {
	if reqId == "" {
		return
	}
	d.pendingMu.Lock()
	ch, ok := d.pending[reqId]
	if ok {
		delete(d.pending, reqId)
	}
	d.pendingMu.Unlock()
	if ok {
		ch <- resp
	}
}

func (d *ManagerDriver) ingestPrinters(raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}

	var parsedList []managerMachineDTO

	// CNCManager.GetJson marshals []string where each item is a JSON-encoded DTO
	var stringItems []string
	if err := json.Unmarshal(raw, &stringItems); err == nil {
		for _, item := range stringItems {
			var dto managerMachineDTO
			if err := json.Unmarshal([]byte(item), &dto); err == nil && dto.UniqueKey != "" {
				parsedList = append(parsedList, dto)
			}
		}
	} else {
		var objItems []managerMachineDTO
		if err := json.Unmarshal(raw, &objItems); err == nil {
			parsedList = objItems
		} else {
			var single managerMachineDTO
			if err := json.Unmarshal(raw, &single); err == nil && single.UniqueKey != "" {
				parsedList = append(parsedList, single)
			}
		}
	}

	if len(parsedList) == 0 {
		return
	}

	d.machinesMu.Lock()
	for _, m := range parsedList {
		if m.ConnectionString != "" {
			d.machinesByCs[m.ConnectionString] = m
		}
	}
	d.machinesMu.Unlock()

	select {
	case d.machinesCh <- struct{}{}:
	default:
	}
}

func (d *ManagerDriver) Request(ctx context.Context, msgType string, payload any, timeout time.Duration) error {
	reqId := fmt.Sprintf("mock-%d", d.reqSeq.Add(1))
	rawData, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	ch := make(chan wsResponse, 1)
	d.pendingMu.Lock()
	d.pending[reqId] = ch
	d.pendingMu.Unlock()

	env := wsEnvelope{
		Type:  msgType,
		ReqId: reqId,
		Data:  rawData,
	}
	frame, err := json.Marshal(env)
	if err != nil {
		return err
	}

	start := time.Now()
	d.metrics.wsRequestsSent.Add(1)

	d.writeMu.Lock()
	_ = d.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	err = d.conn.WriteMessage(websocket.TextMessage, frame)
	d.writeMu.Unlock()
	if err != nil {
		d.pendingMu.Lock()
		delete(d.pending, reqId)
		d.pendingMu.Unlock()
		d.metrics.wsRequestErrors.Add(1)
		return err
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case resp := <-ch:
		d.metrics.wsRPCLatency.Record(time.Since(start))
		if resp.err != nil {
			d.metrics.wsRequestErrors.Add(1)
			return resp.err
		}
		return nil
	case <-timer.C:
		d.pendingMu.Lock()
		delete(d.pending, reqId)
		d.pendingMu.Unlock()
		d.metrics.wsRequestErrors.Add(1)
		return fmt.Errorf("ws request %s timed out", msgType)
	case <-ctx.Done():
		d.pendingMu.Lock()
		delete(d.pending, reqId)
		d.pendingMu.Unlock()
		return ctx.Err()
	}
}

func (d *ManagerDriver) syncMachines(ctx context.Context, wait time.Duration) error {
	// Drain any stale signal before requesting fresh snapshot
	select {
	case <-d.machinesCh:
	default:
	}

	if err := d.Request(ctx, "GetMachines", map[string]any{}, 10*time.Second); err != nil {
		return err
	}
	select {
	case <-d.machinesCh:
	case <-time.After(wait):
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

func (d *ManagerDriver) trackKey(key string) {
	if key == "" {
		return
	}
	d.keysMu.Lock()
	d.registeredKeys[key] = struct{}{}
	d.keysMu.Unlock()
}

func (d *ManagerDriver) trackedKeysSnapshot() []string {
	d.keysMu.Lock()
	defer d.keysMu.Unlock()
	keys := make([]string, 0, len(d.registeredKeys))
	for k := range d.registeredKeys {
		keys = append(keys, k)
	}
	return keys
}

func (d *ManagerDriver) ProvisionAndConnect(
	ctx context.Context,
	printers []*VirtualPrinter,
	concurrency int,
) error {
	if concurrency <= 0 {
		concurrency = 8
	}

	// Fetch existing devices first so we don't duplicate on re-runs
	_ = d.syncMachines(ctx, 400*time.Millisecond)

	// Register missing virtual printers
	added := 0
	for _, p := range printers {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		d.machinesMu.RLock()
		_, exists := d.machinesByCs[p.Address()]
		d.machinesMu.RUnlock()
		if exists {
			continue
		}
		err := d.Request(ctx, "addDevice", map[string]any{
			"CNCName":          p.Name(),
			"connectionString": p.Address(),
			"CncType":          "FDM 3D PRINTER",
			"firmware":         string(p.Firmware()),
		}, 10*time.Second)
		if err != nil {
			return fmt.Errorf("addDevice %s: %w", p.Name(), err)
		}
		added++
	}

	// Refresh machine keys
	if err := d.syncMachines(ctx, 1500*time.Millisecond); err != nil {
		return fmt.Errorf("GetMachines: %w", err)
	}

	// Collect keys to connect
	var toConnect []managerMachineDTO
	d.machinesMu.RLock()
	for _, p := range printers {
		if dto, ok := d.machinesByCs[p.Address()]; ok {
			d.trackKey(dto.UniqueKey)
			if !dto.Flags.Connected {
				toConnect = append(toConnect, dto)
			}
		}
	}
	d.machinesMu.RUnlock()

	fmt.Printf("[driver] registered=%d (newly added=%d), connecting=%d with concurrency=%d...\n",
		len(d.trackedKeysSnapshot()), added, len(toConnect), concurrency)

	// Connect concurrently with worker pool
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var connOk, connErr atomic.Int64

	for _, dto := range toConnect {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(m managerMachineDTO) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := d.Request(ctx, "connect", map[string]any{"uniqueKey": m.UniqueKey}, 20*time.Second); err != nil {
				connErr.Add(1)
				return
			}
			connOk.Add(1)
		}(dto)
	}
	wg.Wait()

	fmt.Printf("[driver] connect batch done: ok=%d errors=%d\n", connOk.Load(), connErr.Load())
	return nil
}

func (d *ManagerDriver) StartGcodeLoad(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		return
	}
	sampleCommands := []string{"M105", "M114", "M27", "G91\nG1 X1.00 F3000\nG90"}

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				keys := d.trackedKeysSnapshot()
				if len(keys) == 0 {
					continue
				}
				key := keys[rand.Intn(len(keys))]
				cmd := sampleCommands[rand.Intn(len(sampleCommands))]
				_ = d.Request(ctx, "command", map[string]any{
					"uniqueKey": key,
					"gcode":     cmd,
				}, 5*time.Second)
			}
		}
	}()
}

// Cleanup removes all mock devices from CNC_Manager (via deleteDevice) and deletes
// any local log/file/report artifacts created by CNC_Manager for those mock printers.
func (d *ManagerDriver) Cleanup(printers []*VirtualPrinter, managerDir string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Ensure WS is open (reconnect if needed)
	if d.conn == nil {
		if err := d.Connect(ctx); err != nil {
			fmt.Printf("[driver] cleanup skipped WS (cannot reconnect): %v\n", err)
		}
	}

	// Refresh devices list from manager so even partially registered printers are found
	if d.conn != nil {
		_ = d.syncMachines(ctx, 1000*time.Millisecond)
		d.machinesMu.RLock()
		for _, p := range printers {
			if dto, ok := d.machinesByCs[p.Address()]; ok {
				d.trackKey(dto.UniqueKey)
			}
		}
		d.machinesMu.RUnlock()
	}

	keys := d.trackedKeysSnapshot()
	deleted := 0
	if d.conn != nil && len(keys) > 0 {
		fmt.Printf("[driver] cleaning up %d mock devices from CNC_Manager...\n", len(keys))
		for _, key := range keys {
			if err := d.Request(ctx, "deleteDevice", map[string]any{"uniqueKey": key}, 3*time.Second); err == nil {
				deleted++
			}
		}
		fmt.Printf("[driver] removed %d/%d mock devices from CNC_Manager\n", deleted, len(keys))
	}

	removedFiles := cleanupLocalManagerArtifacts(managerDir, printers, keys)
	if removedFiles > 0 {
		fmt.Printf("[driver] removed %d local mock log/data artifacts in %s\n", removedFiles, managerDir)
	}
}

func cleanupLocalManagerArtifacts(managerDir string, printers []*VirtualPrinter, keys []string) int {
	if managerDir == "" {
		return 0
	}
	removed := 0

	// Remove <CNCName>.log files created by CNCCore.CreateLogFile()
	for _, p := range printers {
		logPath := filepath.Join(managerDir, p.Name()+".log")
		if err := os.Remove(logPath); err == nil {
			removed++
		}
	}

	// Remove per-device Data/Files/<key> and Data/Reports/<key>
	for _, key := range keys {
		if key == "" {
			continue
		}
		filesDir := filepath.Join(managerDir, "Data", "Files", key)
		if _, err := os.Stat(filesDir); err == nil {
			if err := os.RemoveAll(filesDir); err == nil {
				removed++
			}
		}
		reportPath := filepath.Join(managerDir, "Data", "Reports", key)
		if err := os.Remove(reportPath); err == nil {
			removed++
		}
	}

	return removed
}
