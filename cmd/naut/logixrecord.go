package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/joyautomation/nautilus/internal/apiclient"
)

// `naut logix record` journals what changes in a running controller, one
// JSON object a line, so that a period can be read back afterwards. It
// polls `naut logix serve` (or any nautilus controller) and never writes.

const logixRecordUsage = `naut logix record — journal a controller's tag changes to a file

Usage:
  naut logix record [flags]

Polls a running controller's GET /api/state ("naut logix serve --host <plc>")
and appends to a JSON-lines file every boolean or numeric leaf that changed.
A change shorter than the poll interval, of this command or of the serve,
is not seen. Stop with Ctrl+C.

Flags:
`

// changeEntry is one line of the journal. Exactly one of the four kinds:
// a value (V alone: the first sight of a leaf), a change (From and V), a
// quality change, or a note about the recording itself.
type changeEntry struct {
	T       time.Time `json:"t"`
	Tag     string    `json:"tag,omitempty"`
	From    *float64  `json:"from,omitempty"`
	V       *float64  `json:"v,omitempty"`
	Quality string    `json:"quality,omitempty"`
	Note    string    `json:"note,omitempty"`
}

type recorder struct {
	patterns, excludes []string
	deadband           float64
	last               map[string]float64
	quality            map[string]string
	lost               bool
	out                *json.Encoder
	changes            int
}

func newRecorder(w io.Writer, patterns, excludes []string, deadband float64) *recorder {
	if len(patterns) == 0 {
		patterns = []string{"*"}
	}
	return &recorder{patterns: patterns, excludes: excludes, deadband: deadband,
		last: map[string]float64{}, quality: map[string]string{}, out: json.NewEncoder(w)}
}

// gap notes, once, that nothing is being seen.
func (r *recorder) gap(now time.Time, why string) error {
	if r.lost {
		return nil
	}
	r.lost = true
	return r.out.Encode(changeEntry{T: now, Note: "gap: " + why})
}

// frame journals what differs from the previous poll. A tag, or one member
// of it, whose quality is not good keeps its last value: what is shown then
// is not a reading.
func (r *recorder) frame(now time.Time, tags map[string]any, quality map[string]string) error {
	if r.lost {
		r.lost = false
		if err := r.out.Encode(changeEntry{T: now, Note: "resumed: changes during the gap show at this time"}); err != nil {
			return err
		}
	}
	// What turned bad, and what was bad and is good again.
	turned := map[string]string{}
	for name, q := range quality {
		if q != r.quality[name] && matchesAny(name, r.patterns) && !matchesAny(name, r.excludes) {
			turned[name] = q
		}
	}
	for name := range r.quality {
		if quality[name] == "" {
			turned[name] = "good"
		}
	}
	changed := make([]string, 0, len(turned))
	for name := range turned {
		changed = append(changed, name)
	}
	sort.Strings(changed)
	for _, name := range changed {
		if q := turned[name]; q == "good" {
			delete(r.quality, name)
		} else {
			r.quality[name] = q
		}
		if err := r.out.Encode(changeEntry{T: now, Tag: name, Quality: turned[name]}); err != nil {
			return err
		}
	}
	leaves := map[string]float64{}
	for name, v := range tags {
		flattenLeaves(name, v, leaves)
	}
	for name := range leaves {
		if badQuality(name, quality) {
			delete(leaves, name)
		}
	}
	names := make([]string, 0, len(leaves))
	for name := range leaves {
		if matchesAny(name, r.patterns) && !matchesAny(name, r.excludes) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		v := leaves[name]
		old, seen := r.last[name]
		if seen && (v == old || v-old <= r.deadband && old-v <= r.deadband) {
			continue
		}
		r.last[name] = v
		e := changeEntry{T: now, Tag: name, V: &v}
		if seen {
			e.From = &old
			r.changes++
		}
		if err := r.out.Encode(e); err != nil {
			return err
		}
	}
	return nil
}

// badQuality says whether a leaf, or anything that holds it, is not good.
func badQuality(leaf string, quality map[string]string) bool {
	for {
		if quality[leaf] != "" {
			return true
		}
		i := strings.LastIndexAny(leaf, ".[")
		if i < 0 {
			return false
		}
		leaf = leaf[:i]
	}
}

// poll reads the controller once and journals it.
func (r *recorder) poll(hc *http.Client, source string) error {
	now := time.Now()
	req, err := http.NewRequest("GET", strings.TrimRight(source, "/")+"/api/state", nil)
	if err != nil {
		return err
	}
	apiclient.Authorize(req)
	resp, err := hc.Do(req)
	if err != nil {
		return r.gap(now, "the controller does not answer")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return r.gap(now, "the controller answered "+resp.Status)
	}
	var f struct {
		Tags    map[string]any    `json:"tags"`
		Quality map[string]string `json:"quality"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&f); err != nil {
		return r.gap(now, "the answer could not be read")
	}
	return r.frame(now, f.Tags, f.Quality)
}

func runLogixRecord(args []string) int {
	fs := flag.NewFlagSet("logix record", flag.ContinueOnError)
	source := fs.String("source", "http://localhost:8080", "controller base URL to poll")
	out := fs.String("out", "changes.jsonl", "journal file, appended to")
	interval := fs.Duration("interval", 250*time.Millisecond, "poll interval")
	tags := fs.String("tags", "*", "comma-separated globs of dotted leaf names to record")
	exclude := fs.String("exclude", "", "comma-separated globs to leave out")
	deadband := fs.Float64("deadband", 0, "a number must move by more than this to be recorded")
	fs.Usage = func() { fmt.Fprint(os.Stderr, logixRecordUsage); fs.PrintDefaults() }
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 || *interval <= 0 {
		fs.Usage()
		return 2
	}
	// The journal holds process data: readable by its owner only.
	file, err := os.OpenFile(*out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintln(os.Stderr, "naut logix record:", err)
		return 1
	}
	defer file.Close()

	r := newRecorder(file, splitCSVHist(*tags), splitCSVHist(*exclude), *deadband)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	hc := &http.Client{Timeout: 2 * time.Second}
	tick := time.NewTicker(*interval)
	defer tick.Stop()
	if err := r.out.Encode(changeEntry{T: time.Now(), Note: "recording started"}); err != nil {
		fmt.Fprintln(os.Stderr, "naut logix record:", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "naut logix record: %s -> %s every %s, Ctrl+C to stop\n", *source, *out, *interval)
	status := time.NewTicker(10 * time.Second)
	defer status.Stop()
	for {
		select {
		case <-ctx.Done():
			fmt.Fprintf(os.Stderr, "naut logix record: %d leaves, %d changes\n", len(r.last), r.changes)
			return 0
		case <-status.C:
			state := ""
			if r.lost {
				state = " (NOT receiving: is the serve running?)"
			}
			fmt.Fprintf(os.Stderr, "naut logix record: %d leaves, %d changes%s\n", len(r.last), r.changes, state)
		case <-tick.C:
			if err := r.poll(hc, *source); err != nil {
				fmt.Fprintln(os.Stderr, "naut logix record:", err)
				return 1
			}
		}
	}
}
