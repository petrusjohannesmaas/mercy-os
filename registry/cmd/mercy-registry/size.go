package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

var sizeUnits = map[string]int64{
	"": 1, "b": 1,
	"kb": 1e3, "mb": 1e6, "gb": 1e9, "tb": 1e12,
	"kib": 1 << 10, "mib": 1 << 20, "gib": 1 << 30, "tib": 1 << 40,
}

// parseSize reads 4GiB, 500MB, 1.5GB or a plain number of bytes. KB, MB and GB are powers of
// 1000, KiB, MiB and GiB are powers of 1024.
func parseSize(s string) (int64, error) {
	text := strings.ToLower(strings.TrimSpace(s))
	split := strings.IndexFunc(text, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	number, unit := text, ""
	if split >= 0 {
		number, unit = text[:split], strings.TrimSpace(text[split:])
	}
	factor, ok := sizeUnits[unit]
	if !ok || number == "" {
		return 0, fmt.Errorf("%q is not a size, use something like 4GiB, 500MB or a number of bytes", s)
	}
	n, err := strconv.ParseFloat(number, 64)
	if err != nil || n*float64(factor) >= math.MaxInt64 {
		return 0, fmt.Errorf("%q is not a size, use something like 4GiB, 500MB or a number of bytes", s)
	}
	return int64(n * float64(factor)), nil
}

// sizeFlag lets the flag package read a size.
type sizeFlag struct{ bytes int64 }

func (f *sizeFlag) String() string { return strconv.FormatInt(f.bytes, 10) }

func (f *sizeFlag) Set(s string) error {
	n, err := parseSize(s)
	if err != nil {
		return err
	}
	f.bytes = n
	return nil
}
