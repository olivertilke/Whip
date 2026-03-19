# Whip

Tap your MacBook, crack the whip!

Uses the Apple Silicon MEMS accelerometer (M1/M2/M3/M4) to detect taps on your
laptop and plays a synthesized whip crack sound in response.

## How it works

- Reads raw sensor data from the `AppleSPUHIDDevice` IOKit HID device
  (Bosch BMI286 IMU, accessible via [`taigrr/apple-silicon-accelerometer`](https://github.com/taigrr/apple-silicon-accelerometer))
- Runs signal-processing (STA/LTA, kurtosis, peak detection) via the
  built-in vibration detector to distinguish real taps from baseline motion
- Synthesizes a whip crack on every detected tap (sharp noise transient +
  decaying resonance — no audio files needed)

Credit to:
- [olvvier/apple-silicon-accelerometer](https://github.com/olvvier/apple-silicon-accelerometer) — original Python reverse engineering
- [taigrr/spank](https://github.com/taigrr/spank) — Go implementation reference

## Requirements

- Apple Silicon Mac (M1 or later)
- macOS 11+
- Go 1.26+

## Build & Run

```bash
go mod tidy
go build -o whip .
sudo ./whip
```

## Options

| Flag          | Default | Description                               |
|---------------|---------|-------------------------------------------|
| `--threshold` | `0.3`   | Tap amplitude in g-force (0.05 – 0.50)   |
| `--cooldown`  | `750`   | Minimum ms between whip cracks            |

Increase `--threshold` if ambient vibrations trigger false positives (e.g. on
a desk with keyboard noise). Decrease it if you need to tap very hard.

```bash
# More sensitive, faster repeat
sudo ./whip --threshold 0.15 --cooldown 400

# Less sensitive (hard slap only)
sudo ./whip --threshold 0.45 --cooldown 1000
```

> **Note:** `sudo` is required because the Apple Silicon IMU is only accessible
> via IOKit HID with root privileges.