package main

import (
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"
)

// costLine is one "Check cost" log line, parsed.
type costLine struct {
	checks  int
	average time.Duration
}

// costLines parses every "Check cost" line in log.
func costLines(t *testing.T, log string) []costLine {
	t.Helper()
	var lines []costLine
	for _, line := range strings.Split(log, "\n") {
		if !strings.Contains(line, "Check cost") {
			continue
		}
		var parsed costLine
		for _, field := range strings.Fields(line) {
			key, value, _ := strings.Cut(field, "=")
			var err error
			switch key {
			case "checks":
				parsed.checks, err = strconv.Atoi(value)
			case "average":
				parsed.average, err = time.ParseDuration(value)
			}
			if err != nil {
				t.Fatalf("cannot parse %q in %q: %v", field, line, err)
			}
		}
		lines = append(lines, parsed)
	}
	return lines
}

// The Check cost line gives the average of the Checks since the line before,
// then starts over.
func TestCheckStatsAveragesTheChecksSinceTheLastLine(t *testing.T) {
	buffer := &syncBuffer{}
	log := slog.New(slog.NewTextHandler(buffer, nil))
	stats := checkStats{every: time.Hour, from: time.Now()}
	took := func(cost time.Duration) { stats.add(log, time.Now().Add(-cost)) }
	due := func() { stats.from = time.Now().Add(-stats.every) }

	took(10 * time.Millisecond)
	took(30 * time.Millisecond)
	if lines := costLines(t, buffer.String()); len(lines) != 0 {
		t.Fatalf("%d Check cost lines before -stats was due, want 0; log:\n%s", len(lines), buffer.String())
	}
	due()
	took(20 * time.Millisecond)
	due()
	took(80 * time.Millisecond)

	lines := costLines(t, buffer.String())
	want := []costLine{{checks: 3, average: 20 * time.Millisecond}, {checks: 1, average: 80 * time.Millisecond}}
	if len(lines) != len(want) {
		t.Fatalf("%d Check cost lines, want %d; log:\n%s", len(lines), len(want), buffer.String())
	}
	const tolerance = 5 * time.Millisecond
	for index, line := range lines {
		if line.checks != want[index].checks {
			t.Errorf("line %d: checks=%d, want %d", index+1, line.checks, want[index].checks)
		}
		if line.average < want[index].average || line.average > want[index].average+tolerance {
			t.Errorf("line %d: average=%v, want %v", index+1, line.average, want[index].average)
		}
	}
}
