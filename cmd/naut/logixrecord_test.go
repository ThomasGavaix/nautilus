package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// Only changes are journalled; a tag of bad quality keeps its last value;
// a lost controller is noted once; and a period reads back with the values
// it started from.
func TestLogixRecordAndHistory(t *testing.T) {
	var journal bytes.Buffer
	r := newRecorder(&journal, nil, []string{"Noise*"}, 0.5)
	at := func(s int) time.Time { return time.Date(2026, 1, 2, 10, 0, s, 0, time.UTC) }
	frame := func(s int, step bool, pos float64, q map[string]string) {
		t.Helper()
		tags := map[string]any{"Step": map[string]any{"X": step}, "Pos": pos, "Noise": float64(s), "Name": "text"}
		if err := r.frame(at(s), tags, q); err != nil {
			t.Fatal(err)
		}
	}
	frame(0, false, 10, nil)
	frame(1, false, 10.2, nil) // within the deadband, nothing changed
	frame(2, true, 12, nil)
	frame(3, false, 12, map[string]string{"Step": "stale"}) // not a reading
	for range 2 {
		if err := r.gap(at(4), "the controller does not answer"); err != nil {
			t.Fatal(err)
		}
	}
	frame(5, false, 12, nil)
	// One bad member is left out; the rest of its tag is read.
	if err := r.frame(at(6), map[string]any{"S": map[string]any{"Bad": true, "Ok": true}}, map[string]string{"S.Bad": "bad"}); err != nil {
		t.Fatal(err)
	}
	if s := journal.String(); strings.Contains(s, `"tag":"S.Bad","v"`) || !strings.Contains(s, `"tag":"S.Ok","v":1`) {
		t.Errorf("member quality:\n%s", s)
	}

	if n := strings.Count(journal.String(), "gap:"); n != 1 {
		t.Errorf("gap noted %d times", n)
	}
	for _, unwanted := range []string{"Noise", "Name", "10.2"} {
		if strings.Contains(journal.String(), unwanted) {
			t.Errorf("journal holds %q:\n%s", unwanted, journal.String())
		}
	}
	got, err := historyText(strings.NewReader(journal.String()+`{"t":"cut sho`), historyQuery{From: "10:00:02", To: "10:00:05"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"10:00:02.000  Pos 10 -> 12",
		"10:00:02.000  Step.X 0 -> 1",
		"10:00:03.000  Step quality stale",
		"10:00:04.000  -- gap: the controller does not answer",
		"10:00:05.000  Step quality good",
		"10:00:05.000  Step.X 1 -> 0",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("history is missing %q:\n%s", want, got)
		}
	}
	around, err := historyText(strings.NewReader(journal.String()), historyQuery{At: "10:00:05", Seconds: "1", Tag: "step"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(around, "Step.X = 1") || strings.Contains(around, "Pos ") {
		t.Errorf("around:\n%s", around)
	}
	overview, err := historyText(strings.NewReader(journal.String()), historyQuery{})
	if err != nil || !strings.Contains(overview, "2  Step.X") {
		t.Errorf("overview = %q, %v", overview, err)
	}
}
