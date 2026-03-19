//go:build darwin && arm64

// whip - tap your MacBook, crack the whip!
//
// Uses the Apple Silicon (M1/M2/M3/M4) built-in MEMS accelerometer via
// undocumented IOKit HID (AppleSPUHIDDevice) to detect taps and plays a
// synthesized whip crack sound. Requires sudo.
//
// Usage:
//
//	sudo ./whip [--threshold 0.3] [--cooldown 750]
//
// Sources:
//   - https://github.com/taigrr/apple-silicon-accelerometer
//   - https://github.com/taigrr/spank
//   - https://github.com/olvvier/apple-silicon-accelerometer
package main

import (
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sync"
	"time"

	"github.com/gopxl/beep/v2"
	"github.com/gopxl/beep/v2/speaker"
	"github.com/taigrr/apple-silicon-accelerometer/detector"
	"github.com/taigrr/apple-silicon-accelerometer/sensor"
	"github.com/taigrr/apple-silicon-accelerometer/shm"
)

const audioSampleRate beep.SampleRate = 44100

func main() {
	threshold := flag.Float64("threshold", 0.3, "tap amplitude threshold in g (0.05–0.50)")
	cooldownMs := flag.Int("cooldown", 750, "minimum milliseconds between whip cracks")
	debug := flag.Bool("debug", false, "print amplitude values to calibrate threshold")
	flag.Parse()

	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "whip requires root privileges — run with: sudo ./whip")
		os.Exit(1)
	}

	if err := speaker.Init(audioSampleRate, audioSampleRate.N(time.Second/20)); err != nil {
		fmt.Fprintf(os.Stderr, "speaker init failed: %v\n", err)
		os.Exit(1)
	}

	accelRing, err := shm.CreateRing(shm.NameAccel)
	if err != nil {
		// Try unlinking a stale segment and retrying once.
		_ = (&shm.RingBuffer{}).Unlink()
		accelRing, err = shm.CreateRing(shm.NameAccel)
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to create accelerometer ring buffer: %v\n", err)
			os.Exit(1)
		}
	}
	defer accelRing.Unlink()

	fmt.Printf("Whip ready — tap your MacBook to crack the whip! (threshold: %.2fg, cooldown: %dms)\n",
		*threshold, *cooldownMs)

	cooldown := time.Duration(*cooldownMs) * time.Millisecond

	go runDetector(accelRing, *threshold, cooldown, *debug)

	// sensor.Run blocks forever on the main thread, running the CFRunLoop.
	cfg := sensor.Config{AccelRing: accelRing}
	if err := sensor.Run(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "sensor error: %v\n", err)
		os.Exit(1)
	}
}

func runDetector(ring *shm.RingBuffer, threshold float64, cooldown time.Duration, debug bool) {
	d := detector.New()
	var lastTotal uint64
	var mu sync.Mutex
	var lastWhip time.Time
	start := time.Now()

	var peakAmplitude float64
	var totalSamplesReceived int64
	if debug {
		// Print the rolling peak amplitude every 2 seconds so the user can calibrate.
		go func() {
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				mu.Lock()
				peak := peakAmplitude
				peakAmplitude = 0
				n := totalSamplesReceived
				totalSamplesReceived = 0
				mu.Unlock()
				fmt.Printf("[debug] samples/2s: %d  peak amplitude: %.4f  (threshold: %.2f)\n", n, peak, threshold)
			}
		}()
	}

	var debugRawPrinted int
	for {
		samples, total := ring.ReadNew(lastTotal, shm.AccelScale)
		if len(samples) == 0 {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		lastTotal = total

		if debug {
			mu.Lock()
			totalSamplesReceived += int64(len(samples))
			// Print raw xyz of first few batches to check if data is non-zero.
			if debugRawPrinted < 5 {
				debugRawPrinted++
				s0 := samples[0]
				fmt.Printf("[debug] raw sample[0]: x=%.6f y=%.6f z=%.6f (batch size %d)\n", s0.X, s0.Y, s0.Z, len(samples))
			}
			mu.Unlock()
		}

		// Assign monotonic timestamps spaced at 1/SampleRate apart,
		// with the newest sample at now.
		now := time.Since(start).Seconds()
		dt := 1.0 / float64(detector.SampleRate)
		tFirst := now - float64(len(samples)-1)*dt

		for i, s := range samples {
			t := tFirst + float64(i)*dt
			amplitude := d.Process(s.X, s.Y, s.Z, t)

			if debug {
				mu.Lock()
				if amplitude > peakAmplitude {
					peakAmplitude = amplitude
				}
				mu.Unlock()
			}

			if amplitude >= threshold {
				mu.Lock()
				if time.Since(lastWhip) >= cooldown {
					lastWhip = time.Now()
					gain := math.Min(amplitude/threshold, 3.0)
					if debug {
						fmt.Printf("[debug] TAP detected! amplitude=%.4f → playing whip\n", amplitude)
					}
					go crackWhip(gain)
				}
				mu.Unlock()
			}
		}
	}
}

// crackWhip synthesizes and plays a whip crack sound.
func crackWhip(gain float64) {
	speaker.Play(makeWhipCrack(gain))
}

// makeWhipCrack synthesizes a whip crack as:
//  1. A sharp broadband noise transient (the supersonic crack)
//  2. A brief decaying resonance (the rope/whip body oscillation)
func makeWhipCrack(gain float64) beep.Streamer {
	sr := int(audioSampleRate)
	dur := int(float64(sr) * 0.35) // 350 ms total
	buf := make([][2]float64, dur)

	for i := range buf {
		t := float64(i) / float64(sr)

		// Crack: very fast white-noise transient (decays in ~50ms)
		crackEnv := math.Exp(-t * 70.0)
		crack := (rand.Float64()*2 - 1) * crackEnv

		// Tail: decaying sine ~900 Hz — the resonant whip body
		tailEnv := math.Exp(-t*14.0) * math.Max(0, 1-t*6)
		tail := math.Sin(2*math.Pi*900*t) * tailEnv * 0.28

		// Mix, scale, soft-clip to prevent harsh clipping artifacts
		sample := math.Tanh((crack+tail)*gain*0.9)

		buf[i] = [2]float64{sample, sample}
	}

	return &pcmStream{buf: buf}
}

// pcmStream is a beep.Streamer backed by a static PCM buffer.
type pcmStream struct {
	buf [][2]float64
	pos int
}

func (p *pcmStream) Stream(out [][2]float64) (n int, ok bool) {
	if p.pos >= len(p.buf) {
		return 0, false
	}
	n = copy(out, p.buf[p.pos:])
	p.pos += n
	return n, true
}

func (p *pcmStream) Err() error { return nil }
