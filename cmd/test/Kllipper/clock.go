package klipper

import (
	"context"
	"math"
	"sync"
	"time"
)

// Clock synchronizes host monotonic time with the MCU's hardware tick counter
// and provides tick <-> time conversions plus 32-bit wraparound unwrapping.
type Clock struct {
	mcu *MCU

	mu          sync.RWMutex
	freq        uint64    // Nominal MCU clock frequency in Hz (from config.CLOCK_FREQ).
	synced      bool      // Whether at least one successful sync occurred.
	baseTime    time.Time // Host reference time of last sync.
	baseClock   uint64    // 64-bit MCU tick count at baseTime.
	estFreq     float64   // Estimated effective MCU clock frequency in Hz.
	lastRTT     time.Duration
	lastSyncAt  time.Time
}

func newClock(mcu *MCU, freq uint64) *Clock {
	return &Clock{
		mcu:     mcu,
		freq:    freq,
		estFreq: float64(freq),
	}
}

func (c *Clock) setFreq(freq uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.freq = freq
	if !c.synced || c.estFreq <= 0 {
		c.estFreq = float64(freq)
	}
}

// Freq returns the nominal MCU clock frequency in Hz (CLOCK_FREQ from dictionary).
func (c *Clock) Freq() uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.freq
}

// EffectiveFreq returns the drift-adjusted estimated clock frequency in Hz.
func (c *Clock) EffectiveFreq() float64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.estFreq > 0 {
		return c.estFreq
	}
	return float64(c.freq)
}

// IsSynced reports whether the clock has been synchronized with the MCU at least once.
func (c *Clock) IsSynced() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.synced
}

// LastRTT returns the round-trip time of the most recent clock synchronization.
func (c *Clock) LastRTT() time.Duration {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.lastRTT
}

// SecondsToTicks converts a duration in seconds to MCU clock ticks using the nominal CLOCK_FREQ.
func (c *Clock) SecondsToTicks(sec float64) uint64 {
	if sec <= 0 {
		return 0
	}
	return uint64(math.Round(sec * float64(c.Freq())))
}

// TicksToSeconds converts MCU clock ticks to seconds using the nominal CLOCK_FREQ.
func (c *Clock) TicksToSeconds(ticks uint64) float64 {
	f := c.Freq()
	if f == 0 {
		return 0
	}
	return float64(ticks) / float64(f)
}

// DurationToTicks converts a Go time.Duration to MCU clock ticks.
func (c *Clock) DurationToTicks(d time.Duration) uint64 {
	if d <= 0 {
		return 0
	}
	return c.SecondsToTicks(d.Seconds())
}

// TicksToDuration converts MCU clock ticks to a Go time.Duration.
func (c *Clock) TicksToDuration(ticks uint64) time.Duration {
	return time.Duration(math.Round(c.TicksToSeconds(ticks) * float64(time.Second)))
}

// Sync queries the MCU clock (using get_uptime on initial sync, get_clock thereafter)
// and updates the host-to-MCU clock mapping and drift estimate.
func (c *Clock) Sync(ctx context.Context) error {
	c.mu.RLock()
	alreadySynced := c.synced
	c.mu.RUnlock()

	tStart := time.Now()
	var clock64 uint64
	if !alreadySynced && c.mcu.HasCommand("get_uptime") {
		up, err := c.mcu.GetUptime(ctx)
		if err != nil {
			return err
		}
		clock64 = up.Ticks
	} else {
		clk32, err := c.mcu.GetClock(ctx)
		if err != nil {
			return err
		}
		if alreadySynced {
			clock64 = c.Clock32To64(clk32)
		} else {
			clock64 = uint64(clk32)
		}
	}
	tEnd := time.Now()
	rtt := tEnd.Sub(tStart)
	tMid := tStart.Add(rtt / 2)

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.synced && c.freq > 0 {
		dt := tMid.Sub(c.baseTime).Seconds()
		if dt >= 0.05 && clock64 > c.baseClock {
			measuredFreq := float64(clock64-c.baseClock) / dt
			nominal := float64(c.freq)
			// Clamp frequency estimate within +/- 1% of nominal to reject serial jitter spikes.
			if measuredFreq >= nominal*0.99 && measuredFreq <= nominal*1.01 {
				// Exponential moving average for smooth drift tracking.
				const alpha = 0.2
				c.estFreq = c.estFreq*(1-alpha) + measuredFreq*alpha
			}
		}
	} else if c.freq > 0 {
		c.estFreq = float64(c.freq)
	}

	c.baseTime = tMid
	c.baseClock = clock64
	c.lastRTT = rtt
	c.lastSyncAt = tEnd
	c.synced = true
	return nil
}

// EstimatedClock returns the current estimated 64-bit MCU tick counter.
func (c *Clock) EstimatedClock() uint64 {
	return c.EstimatedClockAt(time.Now())
}

// EstimatedClockAt returns the estimated 64-bit MCU tick counter at host time t.
func (c *Clock) EstimatedClockAt(t time.Time) uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.synced {
		return 0
	}
	dt := t.Sub(c.baseTime).Seconds()
	delta := dt * c.estFreq
	if delta < 0 && uint64(-delta) > c.baseClock {
		return 0
	}
	return uint64(int64(c.baseClock) + int64(math.Round(delta)))
}

// EstimatedClock32 returns the current estimated 32-bit MCU tick counter
// ready to pass into timed MCU commands (e.g. queue_digital_out, query_analog_in).
func (c *Clock) EstimatedClock32() uint32 {
	return uint32(c.EstimatedClock())
}

// EstimatedClock32At returns the estimated 32-bit MCU tick counter at host time t.
func (c *Clock) EstimatedClock32At(t time.Time) uint32 {
	return uint32(c.EstimatedClockAt(t))
}

// FutureClock32 returns an estimated 32-bit MCU clock offset by d into the future.
func (c *Clock) FutureClock32(d time.Duration) uint32 {
	return uint32(c.EstimatedClockAt(time.Now().Add(d)))
}

// Clock32To64 unwraps a 32-bit MCU clock value into a 64-bit monotonic tick count
// relative to the current estimated 64-bit clock (accurate within +/- 2^31 ticks).
func (c *Clock) Clock32To64(clock32 uint32) uint64 {
	est := c.EstimatedClock()
	c.mu.RLock()
	synced := c.synced
	base := c.baseClock
	c.mu.RUnlock()
	if !synced {
		return uint64(clock32)
	}
	ref := est
	if ref == 0 {
		ref = base
	}
	diff := int32(clock32 - uint32(ref))
	res := int64(ref) + int64(diff)
	if res < 0 {
		return 0
	}
	return uint64(res)
}

// ClockToTime converts a 64-bit MCU tick count back to an estimated host time.Time.
func (c *Clock) ClockToTime(clock64 uint64) time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.synced || c.estFreq <= 0 {
		return time.Time{}
	}
	diffTicks := float64(int64(clock64) - int64(c.baseClock))
	dt := time.Duration(math.Round((diffTicks / c.estFreq) * float64(time.Second)))
	return c.baseTime.Add(dt)
}

// StartAutoSync starts a background goroutine that periodically synchronizes the clock
// until ctx is cancelled or the returned stop function is called.
func (c *Clock) StartAutoSync(ctx context.Context, interval time.Duration) func() {
	if interval <= 0 {
		interval = time.Second
	}
	syncCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-syncCtx.Done():
				return
			case <-ticker.C:
				reqCtx, reqCancel := context.WithTimeout(syncCtx, 500*time.Millisecond)
				_ = c.Sync(reqCtx)
				reqCancel()
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
