# Golden cases

Each folder holds inputs and the output of the original Python project `flood-sensor-network`.
The inputs come from its simulator (`tools/simulate.py`, seed 7). The outputs come from its
`tools/ingest.py` and `tools/powerbudget.py`. No value here is typed by hand.

| Case | Kind | Inputs | Extra options | Original exit |
|------|------|--------|---------------|---------------|
| `calm` | clean | 2 sensors, 24 slots, no bad packet | none | 0 |
| `storm` | planted defects | 4 sensors, 7 bad packets (PKT001 to PKT008 except PKT006), one gap | `--max-reject 10` | 0 |
| `storm-strict` | planted defects, default limit | same as `storm` | none | 1 |
| `fault` | edge | low battery, no-echo run, a sensor that stops (stale) | none | 0 |
| `stale-now` | edge | same as `fault` | `--now 2026-06-01T15:30:00Z` (every sensor stale) | 0 |
| `power-example` | clean | example `sensor.json` | none | 0 |

Files per ingest case: `packets.log`, `sensors.json`, `args.txt` (extra options), `expected.json`,
`expected.stdout`, `expected.exit`. The tests compare the report and the stdout as text, with CR removed.

All data is synthetic.
