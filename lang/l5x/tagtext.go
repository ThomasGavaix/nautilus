package l5x

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const maxValueText = 4000

// TagText is one tag's declaration, comments, data type members and the
// value the export saved (not a live value). scope "" looks at the
// controller tag, then at every program's tag of that name. member narrows
// the value: "[6]", "[6].PRE", ".PRE".
func TagText(f *File, name, scope, member string) (string, error) {
	type hit struct {
		scope string
		t     *Tag
	}
	var hits []hit
	find := func(label string, tags []*Tag) {
		for _, t := range tags {
			if strings.EqualFold(t.Name, name) {
				hits = append(hits, hit{label, t})
			}
		}
	}
	if scope == "" {
		find("controller", f.Controller.Tags)
	}
	if len(hits) == 0 {
		for _, p := range f.Controller.Programs {
			if scope == "" || strings.EqualFold(scope, "Program:"+p.Name) {
				find("Program:"+p.Name, p.Tags)
			}
		}
	}
	if len(hits) == 0 {
		return "", fmt.Errorf("l5x: no tag %q", name)
	}
	var b strings.Builder
	for _, h := range hits {
		t := h.t
		kind := t.DataType
		if t.Dimensions != "" {
			kind += "[" + t.Dimensions + "]"
		}
		if t.AliasFor != "" {
			kind = "alias of " + t.AliasFor
		}
		fmt.Fprintf(&b, "%s : %s (%s)\n", t.Name, kind, h.scope)
		if t.Description != "" {
			fmt.Fprintf(&b, "%s\n", t.Description)
		}
		var ops []string
		for op := range t.Comments {
			ops = append(ops, op)
		}
		sort.Strings(ops)
		for _, op := range ops {
			if member == "" || strings.HasPrefix(strings.ToUpper(op), strings.ToUpper(member)) {
				fmt.Fprintf(&b, "  comment %s: %s\n", op, t.Comments[op])
			}
		}
		for _, d := range f.Controller.DataTypes {
			if member != "" || !d.User() || !strings.EqualFold(d.Name, t.DataType) {
				continue
			}
			fmt.Fprintf(&b, "members of %s\n", d.Name)
			for _, m := range d.Members {
				if m.Hidden {
					continue
				}
				dim := ""
				if m.Dimension > 0 {
					dim = "[" + strconv.Itoa(m.Dimension) + "]"
				}
				fmt.Fprintf(&b, "  %s : %s%s %s\n", m.Name, m.DataType, dim, m.Description)
			}
		}
		v, err := valueAt(t.Value, member)
		if err != nil {
			return "", err
		}
		if v == nil {
			b.WriteString("no saved value\n")
			continue
		}
		fmt.Fprintf(&b, "saved value%s: %s\n", member, valueText(v))
	}
	return b.String(), nil
}

// valueAt follows a path of [index] and .member through a decoded value.
func valueAt(v any, path string) (any, error) {
	rest := path
	for rest != "" {
		if strings.HasPrefix(rest, "[") {
			end := strings.IndexByte(rest, ']')
			list, ok := v.([]any)
			if end < 0 || !ok {
				return nil, fmt.Errorf("l5x: no such element %q", path)
			}
			i, err := strconv.Atoi(rest[1:end])
			if err != nil || i < 0 || i >= len(list) {
				return nil, fmt.Errorf("l5x: no element %s of %d", rest[:end+1], len(list))
			}
			v, rest = list[i], rest[end+1:]
			continue
		}
		rest = strings.TrimPrefix(rest, ".")
		end := strings.IndexAny(rest, ".[")
		if end < 0 {
			end = len(rest)
		}
		m, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("l5x: no such member %q", path)
		}
		found := false
		for k, x := range m {
			if strings.EqualFold(k, rest[:end]) {
				v, found = x, true
			}
		}
		if !found {
			return nil, fmt.Errorf("l5x: no member %q", rest[:end])
		}
		rest = rest[end:]
	}
	return v, nil
}

func valueText(v any) string {
	j, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	if len(j) <= maxValueText {
		return string(j)
	}
	if list, ok := v.([]any); ok {
		return fmt.Sprintf("%d elements, too long to show: ask with member, e.g. \"[0]\"", len(list))
	}
	return string(j[:maxValueText]) + "… (ask with member)"
}
