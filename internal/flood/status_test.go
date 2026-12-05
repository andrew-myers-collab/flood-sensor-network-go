package flood

import (
	"math"
	"testing"
)

var cfg = Thresholds{MountHeightCm: 250, WarnCm: 20, FloodCm: 45}

func TestFilterReadings(t *testing.T) {
	cases := []struct {
		in   []int
		want *int
	}{
		{[]int{100, 102, 101, 99, 98}, ptr(100)},
		{[]int{100, NoEcho, 102, NoEcho, 104}, ptr(102)},
		{[]int{100, NoEcho, NoEcho, NoEcho, 104}, nil}, // fewer than 3 valid
		{[]int{100, 101, 103, 104, NoEcho}, ptr(102)},  // even count: floor of the mean of the middle two
	}
	for _, c := range cases {
		got := FilterReadings(c.in)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("FilterReadings(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestDepth(t *testing.T) {
	cases := []struct{ mount, dist, raw, depth float64 }{
		{250, 200, 50, 50},
		{250, 260, -10, 0},
		{150, 150, 0, 0},
	}
	for _, c := range cases {
		if DepthRaw(c.mount, c.dist) != c.raw || Depth(c.mount, c.dist) != c.depth {
			t.Errorf("depth(%v,%v)", c.mount, c.dist)
		}
	}
}

func TestTrend(t *testing.T) {
	line := func(n int, slope float64) []Point {
		var p []Point
		for i := 0; i < n; i++ {
			p = append(p, Point{float64(i * 5), 10 + slope*float64(i*5)})
		}
		return p
	}
	cases := []struct {
		name string
		pts  []Point
		want float64
	}{
		{"fewer than 3 points", line(2, 1), 0},
		{"flat", line(6, 0), 0},
		{"1 cm per min", line(6, 1), 10},
		{"uses only the last 6", append([]Point{{-100, 900}}, line(6, 0.5)...), 5},
		{"same time", []Point{{5, 1}, {5, 2}, {5, 3}}, 0},
	}
	for _, c := range cases {
		if got := Trend(c.pts); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestFsumCompensates(t *testing.T) {
	// Plain addition gives 0 here; the compensated sum keeps the 1.
	if got := fsum([]float64{1e16, 1, -1e16}); got != 1 {
		t.Errorf("fsum = %v, want 1", got)
	}
}

func TestClassifyFault(t *testing.T) {
	cases := []struct {
		name  string
		dist  *int
		dv    int
		noRun int
	}{
		{"3 no echo in a row", nil, 40, 3},
		{"battery below 3.3 V", ptr(200), 32, 0},
		{"depth below -10 cm", ptr(261), 40, 0},
	}
	for _, c := range cases {
		if got := Classify(cfg, c.dist, 0, c.dv, c.noRun, Normal); got != Fault {
			t.Errorf("%s: got %s", c.name, got)
		}
	}
	// Edges that must not fire.
	if got := Classify(cfg, ptr(260), 0, 33, 2, ""); got != Normal {
		t.Errorf("edge: got %s want normal", got)
	}
}

func TestClassifyFloodedHysteresis(t *testing.T) {
	cases := []struct {
		dist int
		prev string
		want string
	}{
		{205, "", Flooded},      // depth 45 = flood_cm
		{206, Normal, Rising},   // depth 44, not flooded before
		{210, Flooded, Flooded}, // depth 40 = flood_cm - 5 holds
		{211, Flooded, Rising},  // depth 39 clears
		{240, Flooded, Normal},  // depth 10
		{230, Normal, Rising},   // depth 20 = warn_cm
		{231, Rising, Normal},   // depth 19
	}
	for _, c := range cases {
		if got := Classify(cfg, ptr(c.dist), 0, 40, 0, c.prev); got != c.want {
			t.Errorf("dist %d prev %q: got %s want %s", c.dist, c.prev, got, c.want)
		}
	}
}

func TestClassifyRisingTrend(t *testing.T) {
	if got := Classify(cfg, ptr(245), 5.01, 40, 0, Normal); got != Rising {
		t.Errorf("trend above 5: got %s", got)
	}
	if got := Classify(cfg, ptr(245), 5.0, 40, 0, Normal); got != Normal {
		t.Errorf("trend of exactly 5: got %s", got)
	}
}

func TestClassifyNoEchoKeepsLastStatus(t *testing.T) {
	if got := Classify(cfg, nil, 0, 40, 1, Flooded); got != Flooded {
		t.Errorf("got %s", got)
	}
	if got := Classify(cfg, nil, 0, 40, 1, ""); got != Unknown {
		t.Errorf("got %s", got)
	}
}

func TestIsStale(t *testing.T) {
	if IsStale(30, 30) || !IsStale(30.5, 30) {
		t.Error("stale is strictly older than stale_min")
	}
}

func TestPowerFormulas(t *testing.T) {
	avg := PowerAverage(0.5, 80, 4, 300)
	if math.Abs(avg-1.56) > 1e-12 {
		t.Errorf("avg = %v", avg)
	}
	capacity, current := 2000.0, 1.56
	if got, want := RuntimeDays(capacity, current), capacity*0.8/(current*24); got != want {
		t.Errorf("days = %v want %v", got, want)
	}
}

func TestPyFloatAndRound(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{4, "4.0"}, {0.12, "0.12"}, {-9.03, "-9.03"}, {math.Copysign(0, -1), "-0.0"},
		{1e-5, "1e-05"}, {1e16, "1e+16"}, {123.5, "123.5"},
	}
	for _, c := range cases {
		if got := pyFloat(c.in); got != c.want {
			t.Errorf("pyFloat(%v) = %s want %s", c.in, got, c.want)
		}
	}
	if round(2.675, 2) != 2.67 || round(0.125, 2) != 0.12 || round(-0.001, 2) != 0 {
		t.Error("round must use the exact binary value and half to even")
	}
	if got := pyString("a\"\u00e9\n"); got != `"a\"\u00e9\n"` {
		t.Errorf("pyString = %s", got)
	}
}
