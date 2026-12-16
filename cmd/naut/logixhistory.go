package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Reading a change journal back: a period, or the moments around one.

type historyQuery struct {
	From, To string // a time of day, or RFC 3339; "" is open
	At       string // instead of From and To: the middle of the window
	Seconds  string // half width of the window around At, default 5
	Tag      string // comma-separated globs, or parts of a name
	Limit    int
}

// parseWhen reads a time; a bare time of day is on the day of ref.
func parseWhen(s string, ref time.Time) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"15:04:05.999", "15:04"} {
		if t, err := time.Parse(layout, s); err == nil {
			y, m, d := ref.Date()
			return time.Date(y, m, d, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), ref.Location()), nil
		}
	}
	return time.Time{}, fmt.Errorf("time %q: want 15:04, 15:04:05 or RFC 3339", s)
}

func wantedTag(tag, filter string) bool {
	if filter == "" {
		return true
	}
	low := strings.ToLower(tag)
	for _, p := range splitCSVHist(filter) {
		p = strings.ToLower(p)
		if strings.Contains(low, p) || matchesAny(low, []string{p}) {
			return true
		}
	}
	return false
}

func num(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }

// historyText is the journal's answer to q. Without a period or a tag it
// is an overview: the time covered and what moves most.
func historyText(journal io.Reader, q historyQuery) (string, error) {
	var entries []changeEntry
	sc := bufio.NewScanner(journal)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var e changeEntry
		// A line cut short by a kill is skipped, not fatal.
		if json.Unmarshal(sc.Bytes(), &e) == nil && !e.T.IsZero() {
			entries = append(entries, e)
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	if len(entries) == 0 {
		return "the journal is empty", nil
	}
	first, last := entries[0].T, entries[len(entries)-1].T

	var from, to time.Time
	var err error
	when := func(s string, into *time.Time) {
		if s != "" && err == nil {
			*into, err = parseWhen(s, last)
		}
	}
	if q.At != "" {
		var at time.Time
		when(q.At, &at)
		half := 5.0
		if v, e := strconv.ParseFloat(q.Seconds, 64); e == nil && v > 0 {
			half = v
		}
		d := time.Duration(half * float64(time.Second))
		from, to = at.Add(-d), at.Add(d)
	} else {
		when(q.From, &from)
		when(q.To, &to)
	}
	if err != nil {
		return "", err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "journal covers %s to %s\n", first.Format("2006-01-02 15:04:05.000"), last.Format("2006-01-02 15:04:05.000"))
	if from.IsZero() && to.IsZero() && q.Tag == "" {
		count := map[string]int{}
		for _, e := range entries {
			if e.From != nil {
				count[e.Tag]++
			}
			if e.Note != "" {
				fmt.Fprintf(&b, "%s  -- %s\n", e.T.Format("15:04:05.000"), e.Note)
			}
		}
		tags := make([]string, 0, len(count))
		for t := range count {
			tags = append(tags, t)
		}
		sort.Slice(tags, func(i, j int) bool {
			return count[tags[i]] > count[tags[j]] || count[tags[i]] == count[tags[j]] && tags[i] < tags[j]
		})
		fmt.Fprintf(&b, "%d tags changed, most often first\n", len(tags))
		for i, t := range tags {
			if i == 40 {
				break
			}
			fmt.Fprintf(&b, "  %d  %s\n", count[t], t)
		}
		return b.String(), nil
	}

	if q.Limit <= 0 {
		q.Limit = 500
	}
	before := map[string]float64{} // values on entering the period
	var lines []string
	total := 0
	for _, e := range entries {
		if e.Note == "" && !wantedTag(e.Tag, q.Tag) {
			continue
		}
		if !from.IsZero() && e.T.Before(from) {
			if e.V != nil {
				before[e.Tag] = *e.V
			}
			continue
		}
		if !to.IsZero() && e.T.After(to) {
			break
		}
		var line string
		switch {
		case e.Note != "":
			line = "-- " + e.Note
		case e.Quality != "":
			line = e.Tag + " quality " + e.Quality
		case e.From != nil:
			line = e.Tag + " " + num(*e.From) + " -> " + num(*e.V)
		case e.V != nil:
			line = e.Tag + " first seen " + num(*e.V)
		}
		total++
		if len(lines) < q.Limit {
			lines = append(lines, e.T.Format("15:04:05.000")+"  "+line)
		}
	}
	// With a tag asked for, say where it stood when the period began.
	if q.Tag != "" && len(before) > 0 && len(before) <= 50 {
		names := make([]string, 0, len(before))
		for n := range before {
			names = append(names, n)
		}
		sort.Strings(names)
		b.WriteString("values on entering the period\n")
		for _, n := range names {
			fmt.Fprintf(&b, "  %s = %s\n", n, num(before[n]))
		}
	}
	fmt.Fprintf(&b, "%d entries, %d shown\n", total, len(lines))
	for _, l := range lines {
		b.WriteString(l + "\n")
	}
	return b.String(), nil
}
