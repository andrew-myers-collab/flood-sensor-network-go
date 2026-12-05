package flood

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// TimeLayout is the time format of the log and the report.
const TimeLayout = "2006-01-02T15:04:05Z"

// RequiredKeys lists the keys each sensor entry must have, in check order.
var RequiredKeys = []string{
	"id", "name", "lat", "lon", "mount_height_cm",
	"road_level_cm", "warn_cm", "flood_cm", "stale_min",
}

// Sensor is one entry of the sensors file.
type Sensor struct {
	ID            string
	Name          string
	Lat, Lon      Number
	MountHeightCm Number
	WarnCm        float64
	FloodCm       float64
	StaleMin      float64
}

// LoadSensors reads and checks the sensors file.
func LoadSensors(path string) ([]Sensor, error) {
	raw, err := readUTF8(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var list []map[string]any
	if err := dec.Decode(&list); err != nil {
		return nil, fmt.Errorf("sensors file: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("sensors file: extra data after the list")
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("sensors file must hold a non-empty list")
	}
	var out []Sensor
	for _, m := range list {
		var missing []string
		for _, k := range RequiredKeys {
			if _, ok := m[k]; !ok {
				missing = append(missing, "'"+k+"'")
			}
		}
		if len(missing) > 0 {
			id, ok := m["id"].(string)
			if !ok {
				id = "?"
			}
			return nil, fmt.Errorf("sensor %s lacks [%s]", id, strings.Join(missing, ", "))
		}
		s, err := sensorFrom(m)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func sensorFrom(m map[string]any) (Sensor, error) {
	var s Sensor
	var ok bool
	if s.ID, ok = m["id"].(string); !ok {
		return s, fmt.Errorf("sensor id must be a string")
	}
	if s.Name, ok = m["name"].(string); !ok {
		return s, fmt.Errorf("sensor %s: name must be a string", s.ID)
	}
	nums := map[string]*Number{"lat": &s.Lat, "lon": &s.Lon, "mount_height_cm": &s.MountHeightCm}
	for _, k := range []string{"lat", "lon", "mount_height_cm", "road_level_cm", "warn_cm", "flood_cm", "stale_min"} {
		n, ok := numberFrom(m[k])
		if !ok {
			return s, fmt.Errorf("sensor %s: %s must be a number", s.ID, k)
		}
		if p, ok := nums[k]; ok {
			*p = n
		}
		switch k {
		case "warn_cm":
			s.WarnCm = n.Value
		case "flood_cm":
			s.FloodCm = n.Value
		case "stale_min":
			s.StaleMin = n.Value
		}
	}
	return s, nil
}

// SensorNum gives the number in an id: DEMO-01 has number 1.
func SensorNum(id string) (int, error) {
	text := id
	if i := strings.LastIndex(id, "-"); i >= 0 {
		text = id[i+1:]
	}
	text = strings.TrimPrefix(strings.TrimSpace(text), "+")
	if text == "" || strings.Trim(text, "0123456789") != "" {
		return 0, fmt.Errorf("invalid sensor number in id %q", id)
	}
	return strconv.Atoi(text)
}

// Entry is one log line. Time is nil for a bad line.
type Entry struct {
	Time     *time.Time
	SensorID string
	Hex      string
}

var stampRE = regexp.MustCompile(`^(\d{4})-(\d{1,2})-(\d{1,2})T(\d{1,2}):(\d{1,2}):(\d{1,2})Z$`)

// ParseTime reads a time like 2026-06-01T12:00:00Z (UTC).
func ParseTime(s string) (time.Time, error) {
	m := stampRE.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}, fmt.Errorf("time data %q does not match format", s)
	}
	v := make([]int, 6)
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	t := time.Date(v[0], time.Month(v[1]), v[2], v[3], v[4], v[5], 0, time.UTC)
	if t.Year() != v[0] || int(t.Month()) != v[1] || t.Day() != v[2] ||
		t.Hour() != v[3] || t.Minute() != v[4] || t.Second() != v[5] {
		return time.Time{}, fmt.Errorf("time data %q is out of range", s)
	}
	return t, nil
}

// ReadLog reads the packet log. Blank lines and # comments are skipped.
func ReadLog(path string) ([]Entry, error) {
	raw, err := readUTF8(path)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 64*1024), len(raw)+1)
	for sc.Scan() {
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		parts := strings.Fields(text)
		if len(parts) != 3 {
			entries = append(entries, Entry{Hex: text})
			continue
		}
		e := Entry{SensorID: parts[1], Hex: parts[2]}
		if t, err := ParseTime(parts[0]); err == nil {
			e.Time = &t
		}
		entries = append(entries, e)
	}
	return entries, sc.Err()
}

func readUTF8(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("%s: not valid UTF-8", path)
	}
	return bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), nil
}

// Row is one sensor in the report. Nil pointers become JSON null.
type Row struct {
	Sensor  Sensor
	Depth   *Number
	Status  string
	Trend   float64
	Battery *float64
	Updated *time.Time
	Stale   bool
}

// Report is the map data file.
type Report struct {
	Generated time.Time
	Sensors   []Row
}

// Stats counts the packets.
type Stats struct {
	Packets, Accepted, Rejected, Sensors, Lost int
	Reasons                                    map[string]int
}

// ReasonText lists the reject counts sorted by rule ID, or "none".
func (s Stats) ReasonText() string {
	var codes []string
	for c := range s.Reasons {
		codes = append(codes, c)
	}
	if len(codes) == 0 {
		return "none"
	}
	sort.Strings(codes)
	for i, c := range codes {
		codes[i] = fmt.Sprintf("%s=%d", c, s.Reasons[c])
	}
	return strings.Join(codes, " ")
}

type track struct {
	points   []Point
	noEcho   int
	status   string
	last     *time.Time
	distance *int
	dv       int
	trend    float64
}

// Run applies the packet rules and the status rules. A nil now means the
// latest valid log time.
func Run(entries []Entry, sensors []Sensor, now *time.Time) (Report, Stats, error) {
	known := map[int]string{}
	tracks := map[string]*track{}
	byID := map[string]Sensor{}
	for _, s := range sensors {
		num, err := SensorNum(s.ID)
		if err != nil {
			return Report{}, Stats{}, err
		}
		known[num] = s.ID
		tracks[s.ID] = &track{}
		byID[s.ID] = s
	}
	checker := NewChecker(known)
	stats := Stats{Packets: len(entries), Sensors: len(sensors), Reasons: map[string]int{}}

	var first, latest *time.Time
	for _, e := range entries {
		if e.Time == nil {
			continue
		}
		if first == nil || e.Time.Before(*first) {
			first = e.Time
		}
		if latest == nil || e.Time.After(*latest) {
			latest = e.Time
		}
	}

	for _, e := range entries {
		pkt, err := checkEntry(checker, e)
		if err != nil {
			pe, ok := err.(*PacketError)
			if !ok {
				return Report{}, Stats{}, err
			}
			stats.Reasons[pe.Code]++
			continue
		}
		stats.Accepted++
		tr, cfg := tracks[e.SensorID], byID[e.SensorID]
		minutes := e.Time.Sub(*first).Seconds() / 60.0
		if pkt.Distance == nil {
			tr.noEcho++
		} else {
			tr.noEcho = 0
			tr.points = append(tr.points, Point{minutes, Depth(cfg.MountHeightCm.Value, float64(*pkt.Distance))})
		}
		tr.trend = Trend(tr.points)
		th := Thresholds{cfg.MountHeightCm.Value, cfg.WarnCm, cfg.FloodCm}
		tr.status = Classify(th, pkt.Distance, tr.trend, pkt.BatteryDV, tr.noEcho, tr.status)
		tr.last, tr.distance, tr.dv = e.Time, pkt.Distance, pkt.BatteryDV
	}
	stats.Rejected = stats.Packets - stats.Accepted
	stats.Lost = checker.Lost()

	if now == nil {
		if latest == nil {
			return Report{}, Stats{}, fmt.Errorf("no valid timestamps; pass --now")
		}
		now = latest
	}
	rep := Report{Generated: *now}
	for _, s := range sensors {
		tr := tracks[s.ID]
		row := Row{Sensor: s, Stale: true, Status: Unknown, Trend: round(tr.trend, 2)}
		if tr.last != nil {
			age := now.Sub(*tr.last).Seconds() / 60.0
			row.Stale = IsStale(age, s.StaleMin)
			if !row.Stale {
				row.Status = tr.status
			}
			if tr.distance != nil {
				row.Depth = depthNumber(s.MountHeightCm, *tr.distance)
			}
			v := round(float64(tr.dv)/10.0, 1)
			row.Battery = &v
			row.Updated = tr.last
		}
		rep.Sensors = append(rep.Sensors, row)
	}
	return rep, stats, nil
}

func checkEntry(c *Checker, e Entry) (Packet, error) {
	if e.Time == nil {
		return Packet{}, reject("PKT001", "bad log line")
	}
	data, err := hex.DecodeString(e.Hex)
	if err != nil {
		return Packet{}, reject("PKT001", "not hex")
	}
	return c.Check(data, e.SensorID)
}

// depthNumber keeps an integer depth for an integer mount height. A
// clipped depth is always the integer 0.
func depthNumber(mount Number, distance int) *Number {
	raw := mount.Value - float64(distance)
	if raw <= 0 {
		return &Number{Value: 0, IsInt: true}
	}
	return &Number{Value: raw, IsInt: mount.IsInt}
}

// JSON writes the report with 2-space indent and a final newline.
func (r Report) JSON() []byte {
	var b bytes.Buffer
	b.WriteString("{\n")
	fmt.Fprintf(&b, "  \"generated\": %s,\n", pyString(r.Generated.Format(TimeLayout)))
	b.WriteString("  \"synthetic\": true,\n")
	b.WriteString("  \"sensors\": [")
	for i, row := range r.Sensors {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("\n    {\n")
		fields := [][2]string{
			{"id", pyString(row.Sensor.ID)},
			{"name", pyString(row.Sensor.Name)},
			{"lat", row.Sensor.Lat.String()},
			{"lon", row.Sensor.Lon.String()},
			{"depth_cm", "null"},
			{"status", pyString(row.Status)},
			{"trend_cm_per_10min", pyFloat(row.Trend)},
			{"battery_v", "null"},
			{"updated", "null"},
			{"stale", strconv.FormatBool(row.Stale)},
		}
		if row.Depth != nil {
			fields[4][1] = row.Depth.String()
		}
		if row.Battery != nil {
			fields[7][1] = pyFloat(*row.Battery)
		}
		if row.Updated != nil {
			fields[8][1] = pyString(row.Updated.Format(TimeLayout))
		}
		for j, f := range fields {
			sep := ","
			if j == len(fields)-1 {
				sep = ""
			}
			fmt.Fprintf(&b, "      %s: %s%s\n", pyString(f[0]), f[1], sep)
		}
		b.WriteString("    }")
	}
	if len(r.Sensors) > 0 {
		b.WriteString("\n  ")
	}
	b.WriteString("]\n}\n")
	return b.Bytes()
}
