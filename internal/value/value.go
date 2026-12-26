// Package value parses component markings for storage and search.
package value

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var marking = regexp.MustCompile(`^([+-]?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+))\s*(?:([pPnNuUµμmkKMGgRr])([0-9]*))?\s*((?i:Ω|ohm|f|hz|h|v|a))?$`)

const (
	Resistance  = "resistance"
	Capacitance = "capacitance"
	Inductance  = "inductance"
	Frequency   = "frequency"
	Voltage     = "voltage"
	Current     = "current"
)

func Dimensions() []string {
	return []string{Resistance, Capacitance, Inductance, Frequency, Voltage, Current}
}

func ValidDimension(kind string) bool {
	return slices.Contains(Dimensions(), kind)
}

var unitDimension = map[string]string{
	"Ω": Resistance, "OHM": Resistance, "F": Capacitance, "H": Inductance,
	"HZ": Frequency, "V": Voltage, "A": Current,
}
var exponent = map[string]string{
	"P": "-12", "N": "-9", "U": "-6", "Μ": "-6", "m": "-3", "": "0", "R": "0", "K": "3", "M": "6", "G": "9",
}

// NeedsHint reports whether a dimension can change the meaning of a
// marking. Explicit units (including R for ohms) always take precedence.
func NeedsHint(raw string) bool {
	parts := marking.FindStringSubmatch(raw)
	return parts != nil && parts[4] == "" && !strings.EqualFold(parts[2], "R")
}

// Parse uses the dimension hint only for markings without a unit. 4u7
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
	kind := unitDimension[unit]
	if prefix == "R" {
		if unit != "" {
			return "", 0, false
		}
		kind = Resistance
	}
	if kind == "" {
		kind = hint
		if hint == "" && (prefix == "K" || prefix == "M") {
			kind = Resistance
		}
	}
	// Round only once so 100nF and 0.1uF compare exactly in PostgreSQL.
	si, err := strconv.ParseFloat(number+"e"+exponent[prefix], 64)
	if kind == "" || err != nil || (si == 0 && strings.ContainsAny(number, "123456789")) {
		return "", 0, false
	}
	return kind, si, true
}
