package flood

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// PowerKeys are the values the power budget reads from the config file.
var PowerKeys = []string{"sleep_mA", "active_mA", "active_s", "period_s", "capacity_mAh"}

// PowerBudget reads a sensor config file and gives the average current
// in mA and the runtime in days. Solar is not counted.
func PowerBudget(path string) (avgMA, days float64, err error) {
	raw, err := readUTF8(path)
	if err != nil {
		return 0, 0, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var cfg map[string]any
	if err := dec.Decode(&cfg); err != nil {
		return 0, 0, fmt.Errorf("config file: %v", err)
	}
	v := map[string]float64{}
	for _, k := range PowerKeys {
		x, ok := cfg[k]
		if !ok {
			return 0, 0, fmt.Errorf("missing key '%s'", k)
		}
		if v[k], err = toFloat(x); err != nil {
			return 0, 0, fmt.Errorf("%s: %v", k, err)
		}
	}
	if v["period_s"] <= 0 || v["active_s"] > v["period_s"] {
		return 0, 0, fmt.Errorf("need 0 < active_s <= period_s")
	}
	avgMA = PowerAverage(v["sleep_mA"], v["active_mA"], v["active_s"], v["period_s"])
	if avgMA <= 0 {
		return 0, 0, fmt.Errorf("average current must be above 0")
	}
	return avgMA, RuntimeDays(v["capacity_mAh"], avgMA), nil
}

// toFloat accepts a JSON number, a numeric string or a boolean.
func toFloat(x any) (float64, error) {
	switch t := x.(type) {
	case json.Number:
		return strconv.ParseFloat(string(t), 64)
	case string:
		return strconv.ParseFloat(strings.TrimSpace(t), 64)
	case bool:
		if t {
			return 1, nil
		}
		return 0, nil
	}
	return 0, fmt.Errorf("not a number: %v", x)
}
