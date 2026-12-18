package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/joyautomation/nautilus/internal/apiclient"
	"github.com/joyautomation/nautilus/lang/l5x"
)

// The values of a running controller for the MCP: `naut logix serve` (or any
// nautilus controller) answers GET /api/state with every tag. The MCP only
// reads it.

type liveSource struct {
	base string
	hc   *http.Client
}

func newLiveSource(base string) *liveSource {
	return &liveSource{base: strings.TrimRight(base, "/"), hc: &http.Client{Timeout: 5 * time.Second}}
}

// liveState is one reading of the controller: every boolean or numeric leaf
// by its dotted name, and the leaves whose quality is not good.
type liveState struct {
	leaves  map[string]float64
	lower   map[string]string // lower-cased name -> name, Logix names are not case-sensitive
	quality map[string]string
	at      time.Time
}

func (l *liveSource) read() (*liveState, error) {
	req, err := http.NewRequest("GET", l.base+"/api/state", nil)
	if err != nil {
		return nil, err
	}
	apiclient.Authorize(req)
	resp, err := l.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("no controller answers at %s: start `naut logix serve --host <plc> --l5x <file>` or give --source", l.base)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("the controller at %s answered %s", l.base, resp.Status)
	}
	var f struct {
		Tags    map[string]any    `json:"tags"`
		Quality map[string]string `json:"quality"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&f); err != nil {
		return nil, fmt.Errorf("the answer of %s could not be read: %v", l.base, err)
	}
	st := &liveState{leaves: map[string]float64{}, lower: map[string]string{}, quality: f.Quality, at: time.Now()}
	for name, v := range f.Tags {
		flattenLeaves(name, v, st.leaves)
	}
	for name := range st.leaves {
		st.lower[strings.ToLower(name)] = name
	}
	return st, nil
}

// lookup gives the value of an operand as a routine of program writes it.
// A program's tag is named Program_Tag in the controller, a controller tag
// by itself.
func (s *liveState) lookup(program, operand string) (float64, bool) {
	operand = strings.ReplaceAll(operand, " ", "")
	for _, name := range []string{program + "_" + operand, operand} {
		if real, ok := s.lower[strings.ToLower(name)]; ok {
			return s.leaves[real], true
		}
	}
	return 0, false
}

const liveMaxLines = 300

// liveValuesText answers the values tool: each name or glob, comma
// separated, against the leaf names. A name without a glob is the leaf, or a
// structure or array with this name, also as Program_Name.
func liveValuesText(f *l5x.File, s *liveState, spec string) string {
	var programs []string
	if f != nil && f.Controller != nil {
		for _, p := range f.Controller.Programs {
			programs = append(programs, p.Name)
		}
	}
	names := make([]string, 0, len(s.leaves))
	for n := range s.leaves {
		names = append(names, n)
	}
	sort.Strings(names)
	want := map[string]bool{}
	var missing []string
	for _, raw := range strings.Split(spec, ",") {
		pat := strings.TrimSpace(raw)
		if pat == "" {
			continue
		}
		found := false
		if strings.ContainsAny(pat, "*?[") {
			for _, n := range names {
				if matchesAny(strings.ToLower(n), []string{strings.ToLower(pat)}) {
					want[n], found = true, true
				}
			}
		} else {
			candidates := []string{strings.ToLower(pat)}
			for _, p := range programs {
				candidates = append(candidates, strings.ToLower(p+"_"+pat))
			}
			for _, n := range names {
				ln := strings.ToLower(n)
				for _, c := range candidates {
					if ln == c || strings.HasPrefix(ln, c+".") || strings.HasPrefix(ln, c+"[") {
						want[n], found = true, true
					}
				}
			}
		}
		if !found {
			missing = append(missing, pat)
		}
	}
	var picked []string
	for n := range want {
		picked = append(picked, n)
	}
	sort.Strings(picked)
	var b strings.Builder
	fmt.Fprintf(&b, "%d values at %s\n", len(picked), s.at.Format("15:04:05"))
	for i, n := range picked {
		if i == liveMaxLines {
			fmt.Fprintf(&b, "… %d more: ask for something narrower\n", len(picked)-i)
			break
		}
		fmt.Fprintf(&b, "%s = %s%s\n", n, strconv.FormatFloat(s.leaves[n], 'g', -1, 64), qualityNote(n, s.quality))
	}
	if len(missing) > 0 {
		fmt.Fprintf(&b, "nothing found for: %s (only boolean and numeric leaves are read; a name is searched as Program_Name too)\n", strings.Join(missing, ", "))
	}
	return b.String()
}

func qualityNote(leaf string, quality map[string]string) string {
	if badQuality(leaf, quality) {
		return " (quality not good: not a reading)"
	}
	return ""
}
