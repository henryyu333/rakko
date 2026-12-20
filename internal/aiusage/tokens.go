package aiusage

// Shared token arithmetic and wording: the usage page, the weekly report and
// the agent cards must compact the same numbers the same way.

import (
	"fmt"
	"strings"
)

// TotalTokens is every token a summary counted: input, output and both cache
// directions.
func TotalTokens(t Totals) int64 {
	return t.Input + t.Output + t.CacheRead + t.CacheWrite
}

// JoinToolNames lists tools the way the pages name them: "a, b".
func JoinToolNames(tools []Tool) string {
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name()
	}
	return strings.Join(names, ", ")
}

// FormatTokens compacts a token count with at most 3 significant digits:
// one decimal under 100 of the unit (4.7M / 39.3K), none at ≥100 (291M /
// 117K) — real-scale KPI lines must stay short enough to fit their cell.
func FormatTokens(n int64) string {
	switch {
	case n <= 0:
		return "0"
	case n < 1_000:
		return fmt.Sprintf("%d", n)
	case n < 1_000_000:
		return compact(float64(n)/1e3, "K")
	case n < 1_000_000_000:
		return compact(float64(n)/1e6, "M")
	default:
		return compact(float64(n)/1e9, "B")
	}
}

// compact renders v with one decimal when v < 100 (dropping a trailing
// .0), none at ≥100: 2.5M and 4.7M keep the digit, 164M and 291M don't.
func compact(v float64, unit string) string {
	if v >= 100 {
		return fmt.Sprintf("%.0f%s", v, unit)
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") + unit
}
