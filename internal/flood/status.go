package flood

import (
	"math"
	"sort"
)

// Status values.
const (
	Normal  = "normal"
	Rising  = "rising"
	Flooded = "flooded"
	Fault   = "fault"
	Unknown = "unknown"
)

// FilterReadings gives the median of the valid readings, or nil when
// fewer than 3 are valid. The firmware sends this value.
func FilterReadings(readings []int) *int {
	var valid []int
	for _, r := range readings {
		if r != NoEcho {
			valid = append(valid, r)
		}
	}
	if len(valid) < 3 {
		return nil
	}
	sort.Ints(valid)
	mid := len(valid) / 2
	m := valid[mid]
	if len(valid)%2 == 0 {
		m = floorDiv(valid[mid-1]+valid[mid], 2)
	}
	return &m
}

func floorDiv(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// DepthRaw is mount height minus distance. It can be negative.
func DepthRaw(mountHeightCm, distanceCm float64) float64 {
	return mountHeightCm - distanceCm
}

// Depth is the water depth, clipped at 0.
func Depth(mountHeightCm, distanceCm float64) float64 {
	return math.Max(0, DepthRaw(mountHeightCm, distanceCm))
}

// Point is one accepted reading: minutes from the log start and depth in cm.
type Point struct {
	Minutes float64
	DepthCm float64
}

// Trend is the least squares slope over the last 6 points in cm per
// 10 min. Fewer than 3 points give 0.
func Trend(points []Point) float64 {
	if len(points) > TrendPoints {
		points = points[len(points)-TrendPoints:]
	}
	n := float64(len(points))
	if len(points) < 3 {
		return 0
	}
	var ts, ds []float64
	for _, p := range points {
		ts = append(ts, p.Minutes)
		ds = append(ds, p.DepthCm)
	}
	meanT := fsum(ts) / n
	meanD := fsum(ds) / n
	var sq, cross []float64
	for _, p := range points {
		sq = append(sq, (p.Minutes-meanT)*(p.Minutes-meanT))
		cross = append(cross, (p.Minutes-meanT)*(p.DepthCm-meanD))
	}
	den := fsum(sq)
	if den == 0 {
		return 0
	}
	return fsum(cross) / den * 10.0
}

// fsum adds with Neumaier compensation, the same as the float sum of
// the reference implementation, so the last bits agree.
func fsum(xs []float64) float64 {
	var s, c float64
	for _, x := range xs {
		t := s + x
		if math.Abs(s) >= math.Abs(x) {
			c += (s - t) + x
		} else {
			c += (x - t) + s
		}
		s = t
	}
	if c != 0 && !math.IsInf(c, 0) && !math.IsNaN(c) {
		s += c
	}
	return s
}

// Thresholds holds the per-sensor values that the status rules use.
type Thresholds struct {
	MountHeightCm float64
	WarnCm        float64
	FloodCm       float64
}

// Classify gives normal, rising, flooded, fault or unknown. prev is the
// last status; it holds the flooded hysteresis.
func Classify(cfg Thresholds, distance *int, trend float64, batteryDV, noEchoRun int, prev string) string {
	if noEchoRun >= FaultNoEcho || batteryDV < LowBatteryDV {
		return Fault
	}
	if distance == nil {
		if prev != "" {
			return prev
		}
		return Unknown
	}
	raw := DepthRaw(cfg.MountHeightCm, float64(*distance))
	if raw < -10 {
		return Fault
	}
	depth := math.Max(0, raw)
	switch {
	case depth >= cfg.FloodCm:
		return Flooded
	case prev == Flooded && depth >= cfg.FloodCm-HysteresisCm:
		return Flooded
	case depth >= cfg.WarnCm || trend > RisingTrend:
		return Rising
	}
	return Normal
}

// IsStale is true when the last accepted packet is older than staleMin.
func IsStale(ageMin, staleMin float64) bool { return ageMin > staleMin }

// PowerAverage is the average current in mA over one period.
func PowerAverage(sleepMA, activeMA, activeS, periodS float64) float64 {
	return (sleepMA*(periodS-activeS) + activeMA*activeS) / periodS
}

// RuntimeDays uses 80 percent of the rated capacity.
func RuntimeDays(capacityMAh, avgMA float64) float64 {
	return capacityMAh * 0.8 / (avgMA * 24)
}
