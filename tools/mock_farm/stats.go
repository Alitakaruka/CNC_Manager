package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

const maxLatencySamples = 10000

type LatencyTracker struct {
	mu      sync.Mutex
	samples []float64
	idx     int
	full    bool
	count   int64
	sum     float64
	max     float64
}

type LatencySummary struct {
	Count int64   `json:"count"`
	AvgMs float64 `json:"avgMs"`
	P50Ms float64 `json:"p50Ms"`
	P95Ms float64 `json:"p95Ms"`
	P99Ms float64 `json:"p99Ms"`
	MaxMs float64 `json:"maxMs"`
}

func NewLatencyTracker() *LatencyTracker {
	return &LatencyTracker{
		samples: make([]float64, 0, 1024),
	}
}

func (l *LatencyTracker) Record(d time.Duration) {
	ms := float64(d.Microseconds()) / 1000.0
	l.mu.Lock()
	l.count++
	l.sum += ms
	if ms > l.max {
		l.max = ms
	}
	if len(l.samples) < maxLatencySamples {
		l.samples = append(l.samples, ms)
	} else {
		l.samples[l.idx] = ms
		l.idx = (l.idx + 1) % maxLatencySamples
		l.full = true
	}
	l.mu.Unlock()
}

func (l *LatencyTracker) Summary() LatencySummary {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.count == 0 || len(l.samples) == 0 {
		return LatencySummary{}
	}

	cp := make([]float64, len(l.samples))
	copy(cp, l.samples)
	sort.Float64s(cp)

	return LatencySummary{
		Count: l.count,
		AvgMs: round2(l.sum / float64(l.count)),
		P50Ms: round2(percentile(cp, 0.50)),
		P95Ms: round2(percentile(cp, 0.95)),
		P99Ms: round2(percentile(cp, 0.99)),
		MaxMs: round2(l.max),
	}
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	pos := int(math.Ceil(p*float64(len(sorted)))) - 1
	if pos < 0 {
		pos = 0
	}
	if pos >= len(sorted) {
		pos = len(sorted) - 1
	}
	return sorted[pos]
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

type Metrics struct {
	startedAt time.Time

	totalPrinters    atomic.Int64
	activeTCPConns   atomic.Int64
	totalTCPAccepts  atomic.Int64
	totalDisconnects atomic.Int64
	tcpErrors        atomic.Int64

	rxMessages atomic.Int64
	txMessages atomic.Int64
	rxBytes    atomic.Int64
	txBytes    atomic.Int64

	wsRequestsSent   atomic.Int64
	wsRequestErrors  atomic.Int64
	wsBroadcastsRecv atomic.Int64
	wsPrintersFrames atomic.Int64
	wsLogFrames      atomic.Int64

	cmdLatency   *LatencyTracker
	wsRPCLatency *LatencyTracker

	rateMu      sync.Mutex
	lastSample  time.Time
	lastTxMsgs  int64
	lastRxMsgs  int64
	lastTxBytes int64
	lastRxBytes int64
	lastWsBcast int64
}

type PrinterSnapshot struct {
	Name       string  `json:"name"`
	Firmware   string  `json:"firmware"`
	Address    string  `json:"address"`
	Connected  bool    `json:"connected"`
	Printing   bool    `json:"printing"`
	Progress   float32 `json:"progress"`
	NozzleTemp float32 `json:"nozzleTemp"`
	BedTemp    float32 `json:"bedTemp"`
	TxMessages int64   `json:"txMessages"`
	RxMessages int64   `json:"rxMessages"`
}

type StatsSnapshot struct {
	Timestamp       string            `json:"timestamp"`
	UptimeSec       float64           `json:"uptimeSec"`
	TotalPrinters   int64             `json:"totalPrinters"`
	ActiveTCPConns  int64             `json:"activeTcpConns"`
	TotalAccepts    int64             `json:"totalTcpAccepts"`
	Disconnects     int64             `json:"disconnects"`
	TCPErrors       int64             `json:"tcpErrors"`
	FirmwareCounts  map[string]int    `json:"firmwareCounts"`
	PrintingCount   int               `json:"printingCount"`
	RxMessages      int64             `json:"rxMessages"`
	TxMessages      int64             `json:"txMessages"`
	RxBytes         int64             `json:"rxBytes"`
	TxBytes         int64             `json:"txBytes"`
	RxMsgPerSec     float64           `json:"rxMsgPerSec"`
	TxMsgPerSec     float64           `json:"txMsgPerSec"`
	RxKBPerSec      float64           `json:"rxKBPerSec"`
	TxKBPerSec      float64           `json:"txKBPerSec"`
	CmdLatency      LatencySummary    `json:"cmdLatency"`
	WSRequestsSent  int64             `json:"wsRequestsSent"`
	WSRequestErrors int64             `json:"wsRequestErrors"`
	WSBroadcasts    int64             `json:"wsBroadcasts"`
	WSBroadcastRate float64           `json:"wsBroadcastPerSec"`
	WSPrintersMsg   int64             `json:"wsPrintersFrames"`
	WSLogMsg        int64             `json:"wsLogFrames"`
	WSRPCLatency    LatencySummary    `json:"wsRpcLatency"`
	Goroutines      int               `json:"goroutines"`
	HeapAllocMB     float64           `json:"heapAllocMB"`
	Printers        []PrinterSnapshot `json:"printers,omitempty"`
}

func NewMetrics() *Metrics {
	now := time.Now()
	return &Metrics{
		startedAt:    now,
		lastSample:   now,
		cmdLatency:   NewLatencyTracker(),
		wsRPCLatency: NewLatencyTracker(),
	}
}

func (m *Metrics) Snapshot(printers []*VirtualPrinter, includePrinters bool) StatsSnapshot {
	now := time.Now()
	rxMsgs := m.rxMessages.Load()
	txMsgs := m.txMessages.Load()
	rxBytes := m.rxBytes.Load()
	txBytes := m.txBytes.Load()
	wsBcast := m.wsBroadcastsRecv.Load()

	m.rateMu.Lock()
	elapsed := now.Sub(m.lastSample).Seconds()
	var rxRate, txRate, rxKBRate, txKBRate, wsBcastRate float64
	if elapsed > 0.05 {
		rxRate = float64(rxMsgs-m.lastRxMsgs) / elapsed
		txRate = float64(txMsgs-m.lastTxMsgs) / elapsed
		rxKBRate = float64(rxBytes-m.lastRxBytes) / 1024.0 / elapsed
		txKBRate = float64(txBytes-m.lastTxBytes) / 1024.0 / elapsed
		wsBcastRate = float64(wsBcast-m.lastWsBcast) / elapsed
		m.lastSample = now
		m.lastRxMsgs = rxMsgs
		m.lastTxMsgs = txMsgs
		m.lastRxBytes = rxBytes
		m.lastTxBytes = txBytes
		m.lastWsBcast = wsBcast
	}
	m.rateMu.Unlock()

	fwCounts := map[string]int{}
	printingCount := 0
	var printerList []PrinterSnapshot
	if includePrinters {
		printerList = make([]PrinterSnapshot, 0, len(printers))
	}

	for _, p := range printers {
		snap := p.Snapshot()
		fwCounts[snap.Firmware]++
		if snap.Printing {
			printingCount++
		}
		if includePrinters {
			printerList = append(printerList, snap)
		}
	}

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	return StatsSnapshot{
		Timestamp:       now.Format(time.RFC3339),
		UptimeSec:       round2(now.Sub(m.startedAt).Seconds()),
		TotalPrinters:   m.totalPrinters.Load(),
		ActiveTCPConns:  m.activeTCPConns.Load(),
		TotalAccepts:    m.totalTCPAccepts.Load(),
		Disconnects:     m.totalDisconnects.Load(),
		TCPErrors:       m.tcpErrors.Load(),
		FirmwareCounts:  fwCounts,
		PrintingCount:   printingCount,
		RxMessages:      rxMsgs,
		TxMessages:      txMsgs,
		RxBytes:         rxBytes,
		TxBytes:         txBytes,
		RxMsgPerSec:     round2(rxRate),
		TxMsgPerSec:     round2(txRate),
		RxKBPerSec:      round2(rxKBRate),
		TxKBPerSec:      round2(txKBRate),
		CmdLatency:      m.cmdLatency.Summary(),
		WSRequestsSent:  m.wsRequestsSent.Load(),
		WSRequestErrors: m.wsRequestErrors.Load(),
		WSBroadcasts:    wsBcast,
		WSBroadcastRate: round2(wsBcastRate),
		WSPrintersMsg:   m.wsPrintersFrames.Load(),
		WSLogMsg:        m.wsLogFrames.Load(),
		WSRPCLatency:    m.wsRPCLatency.Summary(),
		Goroutines:      runtime.NumGoroutine(),
		HeapAllocMB:     round2(float64(mem.HeapAlloc) / (1024 * 1024)),
		Printers:        printerList,
	}
}

func (m *Metrics) PrintConsoleLine(snap StatsSnapshot) {
	fmt.Printf(
		"[STATS %6.0fs] printers=%d active_tcp=%d printing=%d | tx=%.1f msg/s (%.1f KB/s) rx=%.1f msg/s | cmd_p95=%.2fms | ws_req=%d(err=%d) ws_rpc_p95=%.2fms ws_bcast=%.1f/s | goroutines=%d heap=%.1fMB\n",
		snap.UptimeSec,
		snap.TotalPrinters,
		snap.ActiveTCPConns,
		snap.PrintingCount,
		snap.TxMsgPerSec,
		snap.TxKBPerSec,
		snap.RxMsgPerSec,
		snap.CmdLatency.P95Ms,
		snap.WSRequestsSent,
		snap.WSRequestErrors,
		snap.WSRPCLatency.P95Ms,
		snap.WSBroadcastRate,
		snap.Goroutines,
		snap.HeapAllocMB,
	)
}

func (m *Metrics) WriteJSONReport(path string, snap StatsSnapshot) error {
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func startStatsHTTPServer(addr string, metrics *Metrics, getPrinters func() []*VirtualPrinter) *http.Server {
	mux := http.NewServeMux()

	mux.HandleFunc("/stats", func(w http.ResponseWriter, r *http.Request) {
		includePrinters := r.URL.Query().Get("printers") != "0"
		snap := metrics.Snapshot(getPrinters(), includePrinters)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(snap)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(statsDashboardHTML))
	})

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "[stats-http] error: %v\n", err)
		}
	}()

	return srv
}

const statsDashboardHTML = `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>CNC Mock Farm — Load Test Stats</title>
<style>
  body { font-family: ui-sans-serif, system-ui, sans-serif; background: #0f172a; color: #e2e8f0; margin: 0; padding: 24px; }
  h1 { margin: 0 0 16px; font-size: 20px; }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 12px; margin-bottom: 20px; }
  .card { background: #1e293b; border: 1px solid #334155; border-radius: 12px; padding: 14px; }
  .label { font-size: 11px; text-transform: uppercase; color: #94a3b8; letter-spacing: 0.05em; }
  .val { font-size: 22px; font-weight: 700; font-family: ui-monospace, monospace; margin-top: 6px; }
  .sub { font-size: 12px; color: #94a3b8; margin-top: 4px; font-family: ui-monospace, monospace; }
  table { width: 100%; border-collapse: collapse; background: #1e293b; border-radius: 12px; overflow: hidden; font-size: 13px; }
  th, td { padding: 8px 12px; text-align: left; border-bottom: 1px solid #334155; }
  th { background: #0f172a; color: #94a3b8; font-size: 11px; text-transform: uppercase; }
  .ok { color: #34d399; } .off { color: #94a3b8; } .mono { font-family: ui-monospace, monospace; }
</style>
</head>
<body>
  <h1>CNC Mock Farm — Статистика нагрузочного тестирования</h1>
  <div class="grid" id="cards"></div>
  <table>
    <thead>
      <tr>
        <th>Принтер</th><th>Прошивка</th><th>Адрес</th><th>TCP</th><th>Работа</th><th>Температуры</th><th>TX / RX</th>
      </tr>
    </thead>
    <tbody id="rows"></tbody>
  </table>
<script>
async function refresh() {
  try {
    const res = await fetch('/stats');
    const s = await res.json();
    const cards = [
      ['Принтеров / TCP', s.activeTcpConns + ' / ' + s.totalPrinters, 'Печатают: ' + s.printingCount + ' · Разрывы: ' + s.disconnects],
      ['TX поток', s.txMsgPerSec + ' msg/s', s.txKBPerSec + ' KB/s · Всего: ' + s.txMessages],
      ['RX поток', s.rxMsgPerSec + ' msg/s', s.rxKBPerSec + ' KB/s · Всего: ' + s.rxMessages],
      ['Задержка команд', 'p95 ' + s.cmdLatency.p95Ms + ' ms', 'avg ' + s.cmdLatency.avgMs + ' · p99 ' + s.cmdLatency.p99Ms + ' ms'],
      ['WS RPC (Manager)', s.wsRequestsSent + ' (err ' + s.wsRequestErrors + ')', 'p95 ' + s.wsRpcLatency.p95Ms + ' ms · bcast ' + s.wsBroadcastPerSec + '/s'],
      ['Ресурсы Mock', s.heapAllocMB + ' MB', 'Goroutines: ' + s.goroutines + ' · Uptime: ' + Math.round(s.uptimeSec) + 's'],
    ];
    document.getElementById('cards').innerHTML = cards.map(([l, v, sub]) =>
      '<div class="card"><div class="label">' + l + '</div><div class="val">' + v + '</div><div class="sub">' + sub + '</div></div>'
    ).join('');
    const list = (s.printers || []).slice(0, 200);
    document.getElementById('rows').innerHTML = list.map(p =>
      '<tr>' +
      '<td>' + p.name + '</td>' +
      '<td>' + p.firmware + '</td>' +
      '<td class="mono">' + p.address + '</td>' +
      '<td class="' + (p.connected ? 'ok' : 'off') + '">' + (p.connected ? 'ONLINE' : 'IDLE') + '</td>' +
      '<td class="mono">' + (p.printing ? p.progress.toFixed(1) + '%' : '—') + '</td>' +
      '<td class="mono">' + p.nozzleTemp.toFixed(1) + '° / ' + p.bedTemp.toFixed(1) + '°</td>' +
      '<td class="mono">' + p.txMessages + ' / ' + p.rxMessages + '</td>' +
      '</tr>'
    ).join('');
  } catch (e) {}
}
refresh();
setInterval(refresh, 1500);
</script>
</body>
</html>`
