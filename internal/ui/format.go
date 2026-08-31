package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mcquillan/nomad-dispatcher/internal/config"
	"github.com/mcquillan/nomad-dispatcher/internal/stats"
)

// targetTP is the configured target throughput in dispatches per second.
func targetTP(cfg *config.Config) float64 {
	if cfg.Interval <= 0 {
		return 0
	}
	return float64(cfg.Rate) / cfg.Interval.Seconds()
}

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func clock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int64(d / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, (s%3600)/60, s%60)
}

func dur(d time.Duration) string {
	switch {
	case d <= 0:
		return "—"
	case d < time.Millisecond:
		return fmt.Sprintf("%.0fµs", float64(d)/float64(time.Microsecond))
	case d < time.Second:
		return fmt.Sprintf("%.0fms", float64(d)/float64(time.Millisecond))
	default:
		return fmt.Sprintf("%.2fs", d.Seconds())
	}
}

func errbreak(m map[stats.Class]int64) string {
	if len(m) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(m))
	for k, v := range m {
		parts = append(parts, fmt.Sprintf("%s=%d", k, v))
	}
	sort.Strings(parts)
	return strings.Join(parts, " ")
}

// clip truncates s to at most w visible columns, copying ANSI SGR escape
// sequences through without counting them.
func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	var b strings.Builder
	visible := 0
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			j := i + 1
			if j < len(s) && s[j] == '[' {
				j++
				for j < len(s) && !isANSIFinal(s[j]) {
					j++
				}
				if j < len(s) {
					j++
				}
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		if visible >= w {
			b.WriteString("\x1b[0m")
			return b.String()
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		b.WriteRune(r)
		visible++
		i += size
	}
	return b.String()
}

func isANSIFinal(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
