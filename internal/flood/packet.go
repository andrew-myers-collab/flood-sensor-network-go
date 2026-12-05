// Package flood holds the packet rules, the status rules and the gateway
// ingest of the flood sensor network.
package flood

import "fmt"

// Packet layout and limits.
const (
	PktVersion   = 0x01
	PktLen       = 8
	NoEcho       = 0xFFFF
	MaxRangeCm   = 450
	JumpCm       = 100
	JumpAgreeCm  = 20
	HysteresisCm = 5
	LowBatteryDV = 33 // 3.3 V in tenths of a volt
	TrendPoints  = 6
	FaultNoEcho  = 3
	RisingTrend  = 5.0 // cm per 10 min
)

// Reasons maps each packet rule ID to its text.
var Reasons = map[string]string{
	"PKT001": "bad length",
	"PKT002": "bad version",
	"PKT003": "CRC mismatch",
	"PKT004": "unknown sensor",
	"PKT005": "sequence repeated",
	"PKT006": "sequence gap",
	"PKT007": "distance out of range",
	"PKT008": "distance jump",
}

// PacketError tells which rule rejected a packet.
type PacketError struct {
	Code   string
	Detail string
}

func (e *PacketError) Error() string { return e.Code + " " + e.Detail }

func reject(code, format string, a ...any) error {
	return &PacketError{Code: code, Detail: fmt.Sprintf(format, a...)}
}

// CRC8 uses polynomial 0x07 and initial value 0x00.
func CRC8(data []byte) byte {
	var crc byte
	for _, b := range data {
		crc ^= b
		for i := 0; i < 8; i++ {
			if crc&0x80 != 0 {
				crc = crc<<1 ^ 0x07
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// Packet holds the decoded fields. Distance is nil for no echo.
type Packet struct {
	Ver       byte
	SensorNum byte
	Seq       uint16
	Distance  *int
	BatteryDV int
	Lost      int
}

// EncodePacket builds an 8-byte packet. A nil distance means no echo.
func EncodePacket(sensorNum byte, seq uint16, distance *int, batteryDV byte, ver byte) ([]byte, error) {
	d := NoEcho
	if distance != nil {
		d = *distance
	}
	if d < 0 || d > 0xFFFF {
		return nil, fmt.Errorf("distance_cm out of range")
	}
	body := []byte{ver, sensorNum, byte(seq >> 8), byte(seq), byte(d >> 8), byte(d), batteryDV}
	return append(body, CRC8(body)), nil
}

// DecodePacket checks length, version and CRC (PKT001 to PKT003).
func DecodePacket(data []byte) (Packet, error) {
	if len(data) != PktLen {
		return Packet{}, reject("PKT001", "length %d", len(data))
	}
	if data[0] != PktVersion {
		return Packet{}, reject("PKT002", "version %d", data[0])
	}
	if CRC8(data[:7]) != data[7] {
		return Packet{}, reject("PKT003", "CRC mismatch")
	}
	p := Packet{
		Ver:       data[0],
		SensorNum: data[1],
		Seq:       uint16(data[2])<<8 | uint16(data[3]),
		BatteryDV: int(data[6]),
	}
	if d := int(data[4])<<8 | int(data[5]); d != NoEcho {
		p.Distance = &d
	}
	return p, nil
}

type sensorTrack struct {
	seq     uint16
	dist    *int
	pending *int
}

// Checker applies the rules PKT001 to PKT008, one sensor at a time.
type Checker struct {
	known map[int]string
	state map[int]*sensorTrack
	lost  map[int]int
}

// NewChecker takes a map of sensor number to sensor id.
func NewChecker(known map[int]string) *Checker {
	return &Checker{known: known, state: map[int]*sensorTrack{}, lost: map[int]int{}}
}

// Lost gives the total of missed sequence numbers (PKT006) over all sensors.
func (c *Checker) Lost() int {
	total := 0
	for _, n := range c.lost {
		total += n
	}
	return total
}

// Check decodes one packet from the sensor id on the log line.
func (c *Checker) Check(data []byte, sensorID string) (Packet, error) {
	p, err := DecodePacket(data)
	if err != nil {
		return p, err
	}
	num := int(p.SensorNum)
	if id, ok := c.known[num]; !ok || id != sensorID {
		return p, reject("PKT004", "unknown sensor %d", num)
	}
	st, seen := c.state[num]
	if !seen {
		st = &sensorTrack{}
		c.state[num] = st
		c.lost[num] = 0
	} else {
		if p.Seq == st.seq {
			return p, reject("PKT005", "sequence repeated")
		}
		// uint16 arithmetic wraps the same way as a 16-bit counter.
		p.Lost = int(p.Seq - st.seq - 1)
	}
	st.seq = p.Seq
	c.lost[num] += p.Lost
	if p.Distance == nil {
		return p, nil
	}
	d := *p.Distance
	if d > MaxRangeCm {
		return p, reject("PKT007", "distance %d", d)
	}
	if st.dist != nil && abs(d-*st.dist) > JumpCm {
		if st.pending == nil || abs(d-*st.pending) > JumpAgreeCm {
			st.pending = &d
			return p, reject("PKT008", "jump to %d", d)
		}
	}
	st.pending = nil
	st.dist = &d
	return p, nil
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
