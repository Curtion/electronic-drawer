// Package value parses component markings for storage and search.
package value

import (
	"regexp"
	"strconv"
	"strings"
)

var marking = regexp.MustCompile(`^([+-]?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+))\s*(?:([pPnNuUµμmkKMGgRr])([0-9]*))?\s*((?i:Ω|ohm|f|hz|h|v|a))?$`)

var dimensions = map[string]string{
	"Ω": "resistance", "OHM": "resistance", "F": "capacitance", "H": "inductance",
	"HZ": "frequency", "V": "voltage", "A": "current",
}
var exponent = map[string]string{
	"P": "-12", "N": "-9", "U": "-6", "Μ": "-6", "m": "-3", "": "0", "R": "0", "K": "3", "M": "6", "G": "9",
}

// Parse uses the category hint only for markings without a unit. 4u7
// needs a hint, while 4k7 conventionally denotes a resistance.
func Parse(raw, hint string) (string, float64, bool) {
	parts := marking.FindStringSubmatch(strings.TrimSpace(raw))
	if parts == nil {
		return "", 0, false
	}
	number, prefix, fraction, unit := parts[1], parts[2], parts[3], strings.ToUpper(parts[4])
	if prefix != "m" {
		prefix = strings.ToUpper(prefix)
	}
	if fraction != "" {
		if strings.Contains(number, ".") {
			return "", 0, false
		}
		number += "." + fraction
	}
	kind := dimensions[unit]
	if prefix == "R" {
		if unit != "" {
			return "", 0, false
		}
		kind = "resistance"
	}
	if kind == "" {
		kind = hint
		if hint == "" && (prefix == "K" || prefix == "M") {
			kind = "resistance"
		}
	}
	// Round only once so 100nF and 0.1uF compare exactly in PostgreSQL.
	si, err := strconv.ParseFloat(number+"e"+exponent[prefix], 64)
	if kind == "" || err != nil || (si == 0 && strings.ContainsAny(number, "123456789")) {
		return "", 0, false
	}
	return kind, si, true
}
