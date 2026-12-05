> **DRAFT. Demonstration only. Not an official warning. Not field tested.**

Demonstration with synthetic data. Not an official warning. Never drive through flood water: Turn Around, Don't Drown (public National Weather Service message).

# flood-sensor-network-go

[![ci](https://github.com/andrew-myers-collab/flood-sensor-network-go/actions/workflows/ci.yml/badge.svg)](https://github.com/andrew-myers-collab/flood-sensor-network-go/actions/workflows/ci.yml)

A Go port of the Python project `flood-sensor-network`. Low-water crossings flood quickly and people drive into them. The original holds firmware for a low-cost ultrasonic water-level sensor, a Python core that turns raw packets into depth, trend, and status, and a static map page. This port gives the gateway side in Go: it decodes the packet log, applies the same packet rules (PKT001 to PKT008) and status rules, writes the same `data.json` map data, and prints the same power budget. Nobody has bench tested or field tested it. It makes no claim of accuracy or safety.

## Quick start

Go 1.22 or later. Standard library only.

```
go run . demo
go test ./...
```

Other commands:

```
go run . ingest samples/packets.log --sensors samples/sensors.json --out site/data.json --max-reject 10 [--now 2026-06-01T12:00:00Z]
go run . powerbudget samples/sensor.json
```

Exit codes (the same as the original): 0 ok, 1 rejected packets above `--max-reject` (default 0), 2 bad arguments or files.

## Sample of real output

`go run . demo`:

```
DRAFT. Demonstration only. Not an official warning. Not field tested.
packets=282 accepted=275 rejected=7 sensors=4
lost=3 reasons: PKT001=1 PKT002=1 PKT003=1 PKT004=1 PKT005=1 PKT007=1 PKT008=1
wrote site/data.json
average_mA=1.560 runtime_days=42.7
```

The sample log plants 7 bad packets and one sequence gap on purpose, so the demo passes `--max-reject 10`. The first row of `site/data.json`:

```
    {
      "id": "DEMO-01",
      "name": "Demo Creek Crossing",
      "lat": 0.12,
      "lon": 0.21,
      "depth_cm": 52,
      "status": "flooded",
      "trend_cm_per_10min": -9.03,
      "battery_v": 3.9,
      "updated": "2026-06-01T17:55:00Z",
      "stale": false
    },
```

This file is byte-equal to the `site/data.json` of the original for the same input.

## Rules

Packet (8 bytes): `ver` (0x01), `sensor_num`, `seq` (big-endian), `distance_cm` (big-endian, `0xFFFF` = no echo), `battery_dV`, `crc8` (polynomial 0x07, initial 0x00, over bytes 0 to 6). Depth is `mount_height_cm - distance_cm`, clipped at 0.

Reject reasons: PKT001 bad length (also a bad log line or bad hex). PKT002 bad version. PKT003 CRC mismatch. PKT004 unknown sensor. PKT005 repeated sequence. PKT006 sequence gap (accepted, counted as `lost`). PKT007 distance above 450 cm. PKT008 jump above 100 cm in one step (rejected once, accepted if the next packet agrees within 20 cm).

| Status | Rule |
|--------|------|
| `fault` | No echo in 3 packets in a row, or battery below 3.3 V, or depth below -10 cm |
| `flooded` | `depth_cm >= flood_cm`. It clears only when depth is below `flood_cm - 5` |
| `rising` | `depth_cm >= warn_cm`, or trend above 5 cm per 10 min |
| `normal` | None of the above |
| `unknown` | The last accepted packet is older than `stale_min`. A stale sensor never shows `normal` |

Trend is the least squares slope over the last 6 accepted packets (at least 3 needed, else 0). Power: `avg_mA = (sleep_mA*(period_s-active_s) + active_mA*active_s)/period_s` and `days = capacity_mAh*0.8/(avg_mA*24)`. Solar is not counted. The numbers in `samples/sensor.json` are examples. Nobody measured them.

## Design notes

- `internal/flood` holds the core: `packet.go` (CRC, decode, the stateful `Checker` for PKT001 to PKT008), `status.go` (median filter, depth, trend, classify, power), `ingest.go` (sensors file, log, report), `power.go`, and `pyjson.go`. `main.go` is the command line only.
- The report must match the original byte for byte, so `pyjson.go` writes JSON by hand: fixed key order, floats always with a decimal point (`4.0`), non-ASCII escaped, and integer depth kept as an integer.
- Rounding: `round(x, n)` formats the exact binary value with `n` decimals and parses it back. This gives the same result as the original, including ties such as `2.675 -> 2.67`.
- The trend sums with Neumaier compensation, the same as the float sum of the original runtime (Python 3.12 and later), so the last bits of the slope agree before rounding.
- The packet sequence uses `uint16`, so the gap count wraps the same way as the original `& 0xFFFF`.
- Tests are table-driven. `golden/` holds 6 cases made by the original (see `golden/README.md`); the tests compare the report and the stdout as text with CR removed.

## Differences from the original

- Not ported: `tools/simulate.py` (the storm, calm and fault scenario generator). Its output depends on the Python random number stream. The golden inputs and `samples/` were made with the original simulator instead.
- Not ported: `tools/build_site.py` and `site/index.html` (HTML page with SVG map). Out of scope for this port.
- Not ported: `tools/doclint.py` and its rules DOC001 to DOC014. They check the build documents in `docs/` and `parts/parts.csv`, which this port does not carry.
- Not ported: `firmware/code.py` (CircuitPython board code), `docs/`, `parts/`, `samples/bad_docs/`, and `samples/readings.csv`. `FilterReadings` (the firmware median filter) is ported in the core with tests.
- The demo runs `ingest` on the committed storm sample and then `powerbudget`. It does not run a simulator or build a page. It prints the banner line first.
- Commands are subcommands of one program (`ingest`, `powerbudget`, `demo`) instead of separate scripts. Option names are the same. Option abbreviations (such as `--sens`) are not accepted.
- In the sensors file, `id` and `name` must be strings and the numeric keys must be JSON numbers. A wrong type gives exit 2. The original stops with a stack trace for most such files.
- Error message text on stderr is not identical. Exit codes are identical.

## Limits

- Not bench tested, not field tested, not tested on a board.
- No accuracy figure. The sensor has no temperature correction.
- A sensor reboot restarts the sequence number. The gateway counts that as a gap.
- No radio. The log has no timestamps from the sensor. A gateway must add time and id.
- Human checks before any public use: bench test at 20, 100, and 250 cm; dead zone, beam, rain, web and foam effects; two weeks of field test against a staff gauge; radio range and loss; battery runtime and enclosure seal; mounting safety and owner permission; page review with local emergency staff, a screen reader, and a phone.

All data is synthetic.

Coordinates are in a fictional range (lat 0.0 to 0.5, lon 0.0 to 0.5).

## License

MIT License. See `LICENSE`.
