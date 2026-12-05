// Command flood-sensor-network-go decodes sensor packets into map data and
// prints the power budget of a sensor.
//
//	go run . ingest samples/packets.log --sensors samples/sensors.json --out site/data.json [--max-reject N] [--now TIME]
//	go run . powerbudget samples/sensor.json
//	go run . demo
//
// Exit codes: 0 ok, 1 too many rejected packets, 2 bad arguments or files.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"example.com/flood-sensor-network-go/internal/flood"
)

const usage = `usage:
  flood-sensor-network-go ingest LOG --sensors FILE --out FILE [--max-reject N] [--now 2026-06-01T12:00:00Z]
  flood-sensor-network-go powerbudget CONFIG
  flood-sensor-network-go demo
`

const banner = "DRAFT. Demonstration only. Not an official warning. Not field tested."

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "ingest":
		return ingest(args[1:], stdout, stderr)
	case "powerbudget":
		return powerbudget(args[1:], stdout, stderr)
	case "demo":
		return demo(".", filepath.Join("site", "data.json"), stdout, stderr)
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "error: unknown command %q\n%s", args[0], usage)
	return 2
}

// parseArgs splits positional values from --name value and --name=value
// options. Each allowed option takes one value.
func parseArgs(args []string, allowed ...string) (pos []string, opts map[string]string, err error) {
	opts = map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			pos = append(pos, a)
			continue
		}
		name, value, hasValue := strings.Cut(a[2:], "=")
		known := false
		for _, k := range allowed {
			known = known || k == name
		}
		if !known {
			return nil, nil, fmt.Errorf("unrecognized option --%s", name)
		}
		if !hasValue {
			if i+1 >= len(args) {
				return nil, nil, fmt.Errorf("option --%s needs a value", name)
			}
			i++
			value = args[i]
		}
		opts[name] = value
	}
	return pos, opts, nil
}

func ingest(args []string, stdout, stderr io.Writer) int {
	pos, opts, err := parseArgs(args, "sensors", "out", "max-reject", "now")
	if err == nil && len(pos) != 1 {
		err = fmt.Errorf("need exactly one log file")
	}
	for _, k := range []string{"sensors", "out"} {
		if _, ok := opts[k]; err == nil && !ok {
			err = fmt.Errorf("the option --%s is required", k)
		}
	}
	maxReject := 0
	if v, ok := opts["max-reject"]; err == nil && ok {
		if maxReject, err = strconv.Atoi(strings.TrimSpace(v)); err != nil {
			err = fmt.Errorf("invalid --max-reject value %q", v)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "%serror: %v\n", usage, err)
		return 2
	}
	stats, err := ingestFiles(pos[0], opts["sensors"], opts["out"], opts["now"])
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	fmt.Fprintf(stdout, "packets=%d accepted=%d rejected=%d sensors=%d\n",
		stats.Packets, stats.Accepted, stats.Rejected, stats.Sensors)
	fmt.Fprintf(stdout, "lost=%d reasons: %s\n", stats.Lost, stats.ReasonText())
	if stats.Rejected > maxReject {
		return 1
	}
	return 0
}

// ingestFiles reads the inputs, runs the rules and writes the report.
func ingestFiles(logPath, sensorsPath, outPath, nowText string) (flood.Stats, error) {
	sensors, err := flood.LoadSensors(sensorsPath)
	if err != nil {
		return flood.Stats{}, err
	}
	entries, err := flood.ReadLog(logPath)
	if err != nil {
		return flood.Stats{}, err
	}
	var now *time.Time
	if nowText != "" {
		t, err := flood.ParseTime(nowText)
		if err != nil {
			return flood.Stats{}, err
		}
		now = &t
	}
	report, stats, err := flood.Run(entries, sensors, now)
	if err != nil {
		return stats, err
	}
	if dir := filepath.Dir(outPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return stats, err
		}
	}
	return stats, os.WriteFile(outPath, report.JSON(), 0o644)
}

func powerbudget(args []string, stdout, stderr io.Writer) int {
	pos, _, err := parseArgs(args)
	if err == nil && len(pos) != 1 {
		err = fmt.Errorf("need exactly one config file")
	}
	if err != nil {
		fmt.Fprintf(stderr, "%serror: %v\n", usage, err)
		return 2
	}
	avg, days, err := flood.PowerBudget(pos[0])
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	fmt.Fprintf(stdout, "average_mA=%.3f runtime_days=%.1f\n", avg, days)
	return 0
}

// demo runs ingest on the storm sample (7 planted bad packets, so it
// allows 10 rejects) and the power budget on the example config.
func demo(root, outPath string, stdout, stderr io.Writer) int {
	fmt.Fprintln(stdout, banner)
	samples := filepath.Join(root, "samples")
	code := ingest([]string{filepath.Join(samples, "packets.log"),
		"--sensors", filepath.Join(samples, "sensors.json"),
		"--out", outPath, "--max-reject", "10"}, stdout, stderr)
	if code != 0 {
		return code
	}
	fmt.Fprintf(stdout, "wrote %s\n", filepath.ToSlash(outPath))
	return powerbudget([]string{filepath.Join(samples, "sensor.json")}, stdout, stderr)
}
