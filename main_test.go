package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// text reads a file and drops CR, so a CRLF checkout still compares equal.
func text(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r", "")
}

func runCLI(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func writeFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Each golden case holds the inputs, the extra options and the output of
// the reference implementation.
func TestGoldenIngest(t *testing.T) {
	cases := []string{"storm", "storm-strict", "calm", "fault", "stale-now"}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("golden", name)
			out := filepath.Join(t.TempDir(), "data.json")
			args := []string{"ingest", filepath.Join(dir, "packets.log"),
				"--sensors", filepath.Join(dir, "sensors.json"), "--out", out}
			args = append(args, strings.Fields(text(t, filepath.Join(dir, "args.txt")))...)
			code, stdout, stderr := runCLI(args...)
			wantCode, _ := strconv.Atoi(strings.TrimSpace(text(t, filepath.Join(dir, "expected.exit"))))
			if code != wantCode {
				t.Fatalf("exit %d want %d (%s)", code, wantCode, stderr)
			}
			if want := text(t, filepath.Join(dir, "expected.stdout")); stdout != want {
				t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
			}
			if got, want := text(t, out), text(t, filepath.Join(dir, "expected.json")); got != want {
				t.Errorf("report differs:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestGoldenPowerBudget(t *testing.T) {
	dir := filepath.Join("golden", "power-example")
	code, stdout, _ := runCLI("powerbudget", filepath.Join(dir, "sensor.json"))
	if code != 0 || stdout != text(t, filepath.Join(dir, "expected.stdout")) {
		t.Errorf("exit %d stdout %q", code, stdout)
	}
}

func TestSamplesMatchStormGolden(t *testing.T) {
	for _, f := range []string{"packets.log", "sensors.json"} {
		if text(t, filepath.Join("samples", f)) != text(t, filepath.Join("golden", "storm", f)) {
			t.Errorf("samples/%s differs from golden/storm", f)
		}
	}
}

func TestIngestInputErrors(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join("golden", "calm", "packets.log")
	sensors := filepath.Join("golden", "calm", "sensors.json")
	out := filepath.Join(dir, "data.json")
	empty := writeFile(t, dir, "empty.log", "")
	cases := []struct {
		name string
		args []string
		want int
	}{
		{"missing log", []string{"ingest", filepath.Join(dir, "nope.log"), "--sensors", sensors, "--out", out}, 2},
		{"missing sensors", []string{"ingest", logPath, "--sensors", filepath.Join(dir, "nope.json"), "--out", out}, 2},
		{"empty log has no time", []string{"ingest", empty, "--sensors", sensors, "--out", out}, 2},
		{"empty log with --now", []string{"ingest", empty, "--sensors", sensors, "--out", out, "--now", "2026-06-01T12:00:00Z"}, 0},
		{"empty sensors list", []string{"ingest", logPath, "--sensors", writeFile(t, dir, "s0.json", "[]"), "--out", out}, 2},
		{"sensor lacks keys", []string{"ingest", logPath, "--sensors", writeFile(t, dir, "s1.json", `[{"id":"DEMO-01"}]`), "--out", out}, 2},
		{"bad json", []string{"ingest", logPath, "--sensors", writeFile(t, dir, "s2.json", "{"), "--out", out}, 2},
		{"bad --now", []string{"ingest", logPath, "--sensors", sensors, "--out", out, "--now", "yesterday"}, 2},
		{"bad --max-reject", []string{"ingest", logPath, "--sensors", sensors, "--out", out, "--max-reject", "x"}, 2},
		{"wrong option", []string{"ingest", logPath, "--sensors", sensors, "--out", out, "--colour", "red"}, 2},
		{"no --out", []string{"ingest", logPath, "--sensors", sensors}, 2},
		{"no command", nil, 2},
		{"unknown command", []string{"simulate"}, 2},
		{"option with =", []string{"ingest", logPath, "--sensors=" + sensors, "--out=" + out}, 0},
	}
	for _, c := range cases {
		if code, _, _ := runCLI(c.args...); code != c.want {
			t.Errorf("%s: exit %d want %d", c.name, code, c.want)
		}
	}
}

func TestIngestBadLinesArePKT001(t *testing.T) {
	dir := t.TempDir()
	log := writeFile(t, dir, "p.log", strings.Join([]string{
		"# comment",
		"",
		"2026-06-01T12:00:00Z DEMO-01 010103e900f928e3",
		"2026-06-01T12:05:00Z DEMO-01 zz",       // not hex
		"2026-06-01T12:05:00Z DEMO-01",          // two fields
		"2026-13-01T12:05:00Z DEMO-01 010103ea", // bad time
	}, "\n"))
	sensors := filepath.Join("golden", "calm", "sensors.json")
	code, stdout, _ := runCLI("ingest", log, "--sensors", sensors, "--out", filepath.Join(dir, "o", "d.json"))
	want := "packets=4 accepted=1 rejected=3 sensors=2\nlost=0 reasons: PKT001=3\n"
	if code != 1 || stdout != want {
		t.Errorf("exit %d stdout %q", code, stdout)
	}
	report := text(t, filepath.Join(dir, "o", "d.json"))
	if !strings.Contains(report, `"depth_cm": 1,`) || !strings.Contains(report, `"stale": true`) {
		t.Errorf("report:\n%s", report)
	}
}

func TestPowerBudgetErrors(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name, body string
		want       int
	}{
		{"missing key", `{"sleep_mA": 0.5}`, 2},
		{"active longer than period", `{"sleep_mA":0.5,"active_mA":80,"active_s":400,"period_s":300,"capacity_mAh":2000}`, 2},
		{"zero current", `{"sleep_mA":0,"active_mA":0,"active_s":4,"period_s":300,"capacity_mAh":2000}`, 2},
		{"bad value", `{"sleep_mA":"x","active_mA":80,"active_s":4,"period_s":300,"capacity_mAh":2000}`, 2},
		{"numeric strings", `{"sleep_mA":"0.5","active_mA":80,"active_s":4,"period_s":300,"capacity_mAh":2000}`, 0},
	}
	for _, c := range cases {
		p := writeFile(t, dir, "cfg.json", c.body)
		if code, _, _ := runCLI("powerbudget", p); code != c.want {
			t.Errorf("%s: exit %d want %d", c.name, code, c.want)
		}
	}
	if code, _, _ := runCLI("powerbudget", filepath.Join(dir, "missing.json")); code != 2 {
		t.Errorf("missing file: exit %d", code)
	}
}

func TestDemo(t *testing.T) {
	var out, errOut bytes.Buffer
	code := demo(".", filepath.Join(t.TempDir(), "data.json"), &out, &errOut)
	if code != 0 {
		t.Fatalf("demo exit %d: %s", code, errOut.String())
	}
	for _, want := range []string{
		"packets=282 accepted=275 rejected=7 sensors=4",
		"lost=3 reasons: PKT001=1 PKT002=1 PKT003=1 PKT004=1 PKT005=1 PKT007=1 PKT008=1",
		"average_mA=1.560 runtime_days=42.7",
	} {
		if !strings.Contains(out.String(), want+"\n") {
			t.Errorf("demo output lacks %q:\n%s", want, out.String())
		}
	}
}
