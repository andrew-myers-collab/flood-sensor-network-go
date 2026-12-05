package flood

import (
	"errors"
	"testing"
)

func ptr(v int) *int { return &v }

func mustPacket(t *testing.T, num byte, seq uint16, dist *int, dv byte, ver byte) []byte {
	t.Helper()
	p, err := EncodePacket(num, seq, dist, dv, ver)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func code(err error) string {
	var pe *PacketError
	if errors.As(err, &pe) {
		return pe.Code
	}
	if err != nil {
		return "other"
	}
	return ""
}

func TestCRC8KnownValues(t *testing.T) {
	cases := []struct {
		in   []byte
		want byte
	}{
		{[]byte("123456789"), 0xF4}, // CRC-8/SMBUS check value
		{[]byte{}, 0x00},
		{[]byte{0x01, 0x01, 0x03, 0xe9, 0x00, 0xf9, 0x28}, 0xe3}, // first line of the sample log
	}
	for _, c := range cases {
		if got := CRC8(c.in); got != c.want {
			t.Errorf("CRC8(%x) = %#x, want %#x", c.in, got, c.want)
		}
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	cases := []struct {
		dist *int
		seq  uint16
	}{{ptr(249), 1001}, {nil, 0xFFFF}, {ptr(0), 0}}
	for _, c := range cases {
		p, err := DecodePacket(mustPacket(t, 7, c.seq, c.dist, 39, PktVersion))
		if err != nil {
			t.Fatal(err)
		}
		if p.SensorNum != 7 || p.Seq != c.seq || p.BatteryDV != 39 {
			t.Errorf("fields: %+v", p)
		}
		if (c.dist == nil) != (p.Distance == nil) || (c.dist != nil && *c.dist != *p.Distance) {
			t.Errorf("distance: got %v want %v", p.Distance, c.dist)
		}
	}
}

func TestDecodeRules(t *testing.T) {
	good := mustPacket(t, 1, 5, ptr(200), 40, PktVersion)
	badCRC := append([]byte{}, good...)
	badCRC[7] ^= 0xFF
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"good", good, ""},
		{"PKT001 short", good[:7], "PKT001"},
		{"PKT001 long", append(append([]byte{}, good...), 0), "PKT001"},
		{"PKT002 version", mustPacket(t, 1, 5, ptr(200), 40, 2), "PKT002"},
		{"PKT003 crc", badCRC, "PKT003"},
	}
	for _, c := range cases {
		_, err := DecodePacket(c.data)
		if got := code(err); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

// step feeds packets to one checker and returns the rule codes.
func step(t *testing.T, c *Checker, id string, pkts ...[]byte) []string {
	t.Helper()
	var out []string
	for _, p := range pkts {
		_, err := c.Check(p, id)
		out = append(out, code(err))
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPKT004UnknownSensor(t *testing.T) {
	c := NewChecker(map[int]string{1: "DEMO-01"})
	got := step(t, c, "DEMO-99", mustPacket(t, 99, 1, ptr(200), 40, 1))
	got = append(got, step(t, c, "DEMO-02", mustPacket(t, 1, 1, ptr(200), 40, 1))...) // id does not match number
	got = append(got, step(t, c, "DEMO-01", mustPacket(t, 1, 1, ptr(200), 40, 1))...)
	if want := []string{"PKT004", "PKT004", ""}; !equal(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestPKT005RepeatedSequence(t *testing.T) {
	c := NewChecker(map[int]string{1: "DEMO-01"})
	p := mustPacket(t, 1, 10, ptr(200), 40, 1)
	got := step(t, c, "DEMO-01", p, p, mustPacket(t, 1, 11, ptr(200), 40, 1))
	if want := []string{"", "PKT005", ""}; !equal(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	if c.Lost() != 0 {
		t.Errorf("lost = %d", c.Lost())
	}
}

func TestPKT006GapIsAcceptedAndCounted(t *testing.T) {
	cases := []struct {
		first, next uint16
		lost        int
	}{
		{10, 11, 0},
		{10, 14, 3},
		{0xFFFF, 1, 1}, // the counter wraps
		{10, 5, 65530}, // a reboot restarts the sequence
	}
	for _, cs := range cases {
		c := NewChecker(map[int]string{1: "DEMO-01"})
		got := step(t, c, "DEMO-01", mustPacket(t, 1, cs.first, ptr(200), 40, 1), mustPacket(t, 1, cs.next, ptr(200), 40, 1))
		if !equal(got, []string{"", ""}) || c.Lost() != cs.lost {
			t.Errorf("%d->%d: codes %v lost %d, want lost %d", cs.first, cs.next, got, c.Lost(), cs.lost)
		}
	}
}

func TestPKT007DistanceOutOfRange(t *testing.T) {
	c := NewChecker(map[int]string{1: "DEMO-01"})
	got := step(t, c, "DEMO-01",
		mustPacket(t, 1, 1, ptr(450), 40, 1),
		mustPacket(t, 1, 2, ptr(451), 40, 1),
		mustPacket(t, 1, 3, nil, 40, 1))
	if want := []string{"", "PKT007", ""}; !equal(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestPKT008Jump(t *testing.T) {
	cases := []struct {
		name  string
		dists []int
		want  []string
	}{
		{"single spike rejected", []int{200, 350, 201}, []string{"", "PKT008", ""}},
		{"jump confirmed by next", []int{200, 350, 360}, []string{"", "PKT008", ""}},
		{"jump not confirmed", []int{200, 350, 380, 400}, []string{"", "PKT008", "PKT008", ""}},
		{"100 cm is not a jump", []int{200, 300}, []string{"", ""}},
	}
	for _, cs := range cases {
		c := NewChecker(map[int]string{1: "DEMO-01"})
		var pkts [][]byte
		for i, d := range cs.dists {
			pkts = append(pkts, mustPacket(t, 1, uint16(i+1), ptr(d), 40, 1))
		}
		if got := step(t, c, "DEMO-01", pkts...); !equal(got, cs.want) {
			t.Errorf("%s: got %v want %v", cs.name, got, cs.want)
		}
	}
}

func TestReasonsHaveAllRuleIDs(t *testing.T) {
	for _, id := range []string{"PKT001", "PKT002", "PKT003", "PKT004", "PKT005", "PKT006", "PKT007", "PKT008"} {
		if Reasons[id] == "" {
			t.Errorf("missing %s", id)
		}
	}
}
