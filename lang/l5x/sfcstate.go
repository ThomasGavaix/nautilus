package l5x

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

// An SFC read as a state machine: for each step what runs in it, what
// leaves it and under which condition. With the values of a running
// controller it also says which steps are active, for how long, and for a
// transition that does not fire, which part of its condition holds it.

// Lookup gives the current value of an operand as a routine of program
// writes it ("R060_G[2].DN"); false when it has none. A nil Lookup is no
// controller.
type Lookup func(program, operand string) (float64, bool)

// SFCText reads the SFC routine ref.
func SFCText(f *File, ref string, live Lookup) (string, error) {
	o, err := findRoutine(f, ref, true)
	if err != nil {
		return "", err
	}
	if o.r.Type != "SFC" {
		return "", fmt.Errorf("l5x: %s/%s is %s, not an SFC", o.scope, o.r.Name, o.r.Type)
	}
	m, err := drawSFC(o)
	if err != nil {
		return "", err
	}
	condition := sfcConditions(o)
	program := ""
	if strings.HasPrefix(o.scope, "Program:") {
		program = o.owner
	}
	value := func(operand string) (float64, bool) {
		if live == nil || program == "" {
			return 0, false
		}
		return live(program, operand)
	}
	active := map[string]bool{}
	for _, s := range m.Steps {
		if v, ok := value(s.Name + ".X"); ok && v != 0 {
			active[s.Name] = true
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s/%s (SFC)", o.scope, o.r.Name)
	switch {
	case live == nil:
		b.WriteString(", no live values\n")
	case len(active) == 0:
		b.WriteString(", live: no step is active (or the controller has none of these tags)\n")
	default:
		fmt.Fprintf(&b, ", live: %d active\n", len(active))
	}
	if o.r.Description != "" {
		fmt.Fprintln(&b, o.r.Description)
	}
	entering := map[string][]string{}
	for _, t := range m.Trans {
		for _, to := range t.To {
			entering[to] = append(entering[to], t.Name)
		}
	}
	for _, s := range m.Steps {
		b.WriteString("\n" + s.Name)
		if s.Initial {
			b.WriteString(" (initial)")
		}
		if active[s.Name] {
			b.WriteString("  ACTIVE")
			if ms, ok := value(s.Name + ".T"); ok {
				fmt.Fprintf(&b, " for %.1f s", ms/1000)
			}
		}
		b.WriteString("\n")
		for _, a := range s.Actions {
			fmt.Fprintf(&b, "  runs %s %s\n", a.Qualifier, a.Target)
		}
		if from := entering[s.Name]; len(from) > 0 {
			fmt.Fprintf(&b, "  entered by %s\n", strings.Join(from, ", "))
		}
		for _, t := range m.Trans {
			if !contains(t.From, s.Name) {
				continue
			}
			cond, ok := condition[t.Name]
			if !ok {
				cond = t.Cond
			}
			fmt.Fprintf(&b, "  %s -> %s when %s\n", t.Name, strings.Join(t.To, " + "), conditionText(cond))
			if !active[s.Name] || live == nil {
				continue
			}
			if idle := inactive(t.From, active); len(idle) > 0 {
				fmt.Fprintf(&b, "    waits for the other steps: %s\n", strings.Join(idle, ", "))
				continue
			}
			fmt.Fprintf(&b, "    now: %s\n", conditionState(cond, value))
		}
	}
	return b.String(), nil
}

// sfcConditions are the conditions of an SFC's transitions by name, one
// line to a line of the export. The model joins them with a space, so a //
// comment would swallow the rest of the condition.
func sfcConditions(o owned) map[string]string {
	out := map[string]string{}
	var c sfcContent
	if xml.Unmarshal(o.r.Raw, &c) == nil {
		for _, t := range c.Transitions {
			out[t.Operand] = sfcText(t.Lines, "\n")
		}
	}
	return out
}

// conditionText is a condition on one line, its // comments after it.
func conditionText(raw string) string {
	var comments []string
	for _, l := range strings.Split(raw, "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "//") {
			comments = append(comments, strings.TrimSpace(strings.TrimPrefix(l, "//")))
		}
	}
	out := oneLine(raw)
	if len(comments) > 0 {
		out += "   // " + strings.Join(comments, " ")
	}
	return out
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func inactive(steps []string, active map[string]bool) []string {
	var out []string
	for _, s := range steps {
		if !active[s] {
			out = append(out, s+" (not active)")
		}
	}
	return out
}

func oneLine(s string) string {
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "//") {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, " ")
}

// conditionState says whether a condition holds and what keeps it from.
func conditionState(cond string, value func(string) (float64, bool)) string {
	n, err := parseCondition(cond)
	if err != nil {
		return "not evaluated (" + err.Error() + ")"
	}
	v, known := n.eval(value)
	switch {
	case known && v != 0:
		return "TRUE: it fires"
	case !known:
		return "unknown: " + strings.Join(n.blocking(value), "; ")
	}
	return "false, held by " + strings.Join(n.blocking(value), "; ")
}

// A condition is an ST expression: and (&), or, xor, not, comparisons,
// arithmetic, operands and numbers. A call such as ABS(x) is a value this
// cannot compute.

type cnode interface {
	eval(func(string) (float64, bool)) (float64, bool)
	// blocking lists the leaves that keep the node from being true.
	blocking(func(string) (float64, bool)) []string
	text() string
}

type (
	cnum  struct{ v float64 }
	cref  struct{ name string }
	ccall struct{ src string }
	cnot  struct{ x cnode }
	cbin  struct {
		op   string
		l, r cnode
	}
)

func fmtValue(v float64) string { return strconv.FormatFloat(v, 'g', 6, 64) }

func (n cnum) eval(func(string) (float64, bool)) (float64, bool) { return n.v, true }
func (n cnum) blocking(func(string) (float64, bool)) []string    { return nil }
func (n cnum) text() string                                      { return fmtValue(n.v) }

func (n cref) eval(val func(string) (float64, bool)) (float64, bool) { return val(n.name) }
func (n cref) text() string                                          { return n.name }
func (n cref) blocking(val func(string) (float64, bool)) []string {
	if v, ok := val(n.name); ok {
		return []string{n.name + " = " + fmtValue(v)}
	}
	return []string{n.name + " = ? (no value)"}
}

func (n ccall) eval(func(string) (float64, bool)) (float64, bool) { return 0, false }
func (n ccall) text() string                                      { return n.src }
func (n ccall) blocking(func(string) (float64, bool)) []string {
	return []string{n.src + " (not computed)"}
}

func (n cnot) text() string { return "not " + n.x.text() }
func (n cnot) eval(val func(string) (float64, bool)) (float64, bool) {
	v, ok := n.x.eval(val)
	if !ok {
		return 0, false
	}
	if v == 0 {
		return 1, true
	}
	return 0, true
}
func (n cnot) blocking(val func(string) (float64, bool)) []string {
	return []string{describe(n, val) + " (" + n.x.text() + " must be false)"}
}

func (n cbin) text() string { return "(" + n.l.text() + " " + n.op + " " + n.r.text() + ")" }

func (n cbin) eval(val func(string) (float64, bool)) (float64, bool) {
	a, aok := n.l.eval(val)
	b, bok := n.r.eval(val)
	truth := func(v float64) bool { return v != 0 }
	boolf := func(t bool) float64 {
		if t {
			return 1
		}
		return 0
	}
	switch n.op {
	case "and":
		if aok && !truth(a) || bok && !truth(b) {
			return 0, true
		}
		if aok && bok {
			return 1, true
		}
		return 0, false
	case "or":
		if aok && truth(a) || bok && truth(b) {
			return 1, true
		}
		if aok && bok {
			return 0, true
		}
		return 0, false
	}
	if !aok || !bok {
		return 0, false
	}
	switch n.op {
	case "xor":
		return boolf(truth(a) != truth(b)), true
	case "=":
		return boolf(a == b), true
	case "<>":
		return boolf(a != b), true
	case "<":
		return boolf(a < b), true
	case "<=":
		return boolf(a <= b), true
	case ">":
		return boolf(a > b), true
	case ">=":
		return boolf(a >= b), true
	case "+":
		return a + b, true
	case "-":
		return a - b, true
	case "*":
		return a * b, true
	case "/":
		if b == 0 {
			return 0, false
		}
		return a / b, true
	case "mod":
		if b == 0 {
			return 0, false
		}
		return float64(int64(a) % int64(b)), true
	}
	return 0, false
}

func (n cbin) blocking(val func(string) (float64, bool)) []string {
	var out []string
	switch n.op {
	case "and":
		for _, c := range []cnode{n.l, n.r} {
			if v, ok := c.eval(val); !ok || v == 0 {
				out = append(out, c.blocking(val)...)
			}
		}
	case "or":
		out = append(n.l.blocking(val), n.r.blocking(val)...)
	default:
		out = []string{describe(n, val)}
	}
	return out
}

// describe writes a node with the value of each operand in it.
func describe(n cnode, val func(string) (float64, bool)) string {
	var refs []string
	seen := map[string]bool{}
	var walk func(cnode)
	walk = func(c cnode) {
		switch x := c.(type) {
		case cref:
			if !seen[x.name] {
				seen[x.name] = true
				v := "?"
				if f, ok := val(x.name); ok {
					v = fmtValue(f)
				}
				refs = append(refs, x.name+"="+v)
			}
		case cnot:
			walk(x.x)
		case cbin:
			walk(x.l)
			walk(x.r)
		}
	}
	walk(n)
	return strings.TrimSuffix(strings.TrimPrefix(n.text(), "("), ")") + " [" + strings.Join(refs, ", ") + "]"
}

type ctok struct {
	kind byte // n number, r operand, k keyword, o operator, c call
	s    string
}

func tokenize(src string) ([]ctok, error) {
	src = blankComments(src)
	var out []ctok
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c >= '0' && c <= '9' || c == '.' && i+1 < len(src) && src[i+1] >= '0' && src[i+1] <= '9':
			j := i
			for j < len(src) && (src[j] >= '0' && src[j] <= '9' || src[j] == '.' || src[j] == '#' || src[j] == '_' ||
				(src[j] == 'e' || src[j] == 'E') && j+1 < len(src) && (src[j+1] == '-' || src[j+1] == '+' || src[j+1] >= '0' && src[j+1] <= '9')) {
				if (src[j] == 'e' || src[j] == 'E') && j+1 < len(src) && (src[j+1] == '-' || src[j+1] == '+') {
					j++
				}
				j++
			}
			out = append(out, ctok{'n', src[i:j]})
			i = j
		case isIdentStart(c) || c == '\\':
			j := i
			if c == '\\' {
				j++
			}
			for j < len(src) && (isIdentByte(src[j]) || src[j] == '.' || src[j] == '[') {
				if src[j] == '[' {
					depth := 0
					for j < len(src) {
						if src[j] == '[' {
							depth++
						} else if src[j] == ']' {
							depth--
							if depth == 0 {
								j++
								break
							}
						}
						j++
					}
					continue
				}
				j++
			}
			word := src[i:j]
			if k := strings.ToLower(word); k == "and" || k == "or" || k == "xor" || k == "not" {
				out = append(out, ctok{'k', k})
			} else if k == "mod" {
				out = append(out, ctok{'o', k})
			} else if k == "true" || k == "false" {
				out = append(out, ctok{'n', map[string]string{"true": "1", "false": "0"}[k]})
			} else if j < len(src) && src[j] == '(' {
				depth, k := 0, j
				for ; k < len(src); k++ {
					if src[k] == '(' {
						depth++
					} else if src[k] == ')' {
						depth--
						if depth == 0 {
							k++
							break
						}
					}
				}
				out = append(out, ctok{'c', src[i:k]})
				j = k
			} else {
				out = append(out, ctok{'r', strings.ReplaceAll(word, " ", "")})
			}
			i = j
		default:
			two := ""
			if i+1 < len(src) {
				two = src[i : i+2]
			}
			switch {
			case two == "<>" || two == "<=" || two == ">=":
				out = append(out, ctok{'o', two})
				i += 2
			case strings.ContainsRune("=<>+-*/()&|", rune(c)):
				out = append(out, ctok{'o', string(c)})
				i++
			default:
				return nil, fmt.Errorf("unexpected %q", c)
			}
		}
	}
	return out, nil
}

type cparser struct {
	toks []ctok
	pos  int
}

func (p *cparser) peek() ctok {
	if p.pos < len(p.toks) {
		return p.toks[p.pos]
	}
	return ctok{}
}

func (p *cparser) accept(kind byte, s ...string) (string, bool) {
	t := p.peek()
	if t.kind != kind {
		return "", false
	}
	if len(s) == 0 {
		p.pos++
		return t.s, true
	}
	for _, x := range s {
		if t.s == x {
			p.pos++
			return t.s, true
		}
	}
	return "", false
}

// level parses one precedence level: operands separated by the operators.
func (p *cparser) level(next func() (cnode, error), kind byte, ops ...string) (cnode, error) {
	l, err := next()
	if err != nil {
		return nil, err
	}
	for {
		op, ok := p.accept(kind, ops...)
		if !ok {
			return l, nil
		}
		r, err := next()
		if err != nil {
			return nil, err
		}
		l = cbin{op, l, r}
	}
}

func (p *cparser) or() (cnode, error)  { return p.level(p.xor, 'k', "or") }
func (p *cparser) xor() (cnode, error) { return p.level(p.and, 'k', "xor") }
func (p *cparser) and() (cnode, error) { return p.level(p.equal, 'k', "and") }

func parseCondition(src string) (cnode, error) {
	toks, err := tokenize(src)
	if err != nil {
		return nil, err
	}
	if len(toks) == 0 {
		return nil, fmt.Errorf("empty")
	}
	p := &cparser{toks: normalizeAnd(toks)}
	n, err := p.or()
	if err != nil {
		return nil, err
	}
	if p.pos != len(p.toks) {
		return nil, fmt.Errorf("unexpected %q", p.peek().s)
	}
	return n, nil
}

// normalizeAnd writes `&` and `|` as the keywords, so each level has one
// kind of operator token.
func normalizeAnd(toks []ctok) []ctok {
	out := make([]ctok, len(toks))
	for i, t := range toks {
		if t.kind == 'o' && t.s == "&" {
			t = ctok{'k', "and"}
		} else if t.kind == 'o' && t.s == "|" {
			t = ctok{'k', "or"}
		}
		out[i] = t
	}
	return out
}

func (p *cparser) equal() (cnode, error)      { return p.level(p.relational, 'o', "=", "<>") }
func (p *cparser) relational() (cnode, error) { return p.level(p.additive, 'o', "<", "<=", ">", ">=") }
func (p *cparser) additive() (cnode, error)   { return p.level(p.multiplicative, 'o', "+", "-") }
func (p *cparser) multiplicative() (cnode, error) {
	return p.level(p.unary, 'o', "*", "/", "mod")
}

func (p *cparser) unary() (cnode, error) {
	if _, ok := p.accept('k', "not"); ok {
		x, err := p.unary()
		return cnot{x}, err
	}
	if _, ok := p.accept('o', "-"); ok {
		x, err := p.unary()
		return cbin{"-", cnum{0}, x}, err
	}
	return p.primary()
}

func (p *cparser) primary() (cnode, error) {
	t := p.peek()
	switch t.kind {
	case 'n':
		p.pos++
		v, err := strconv.ParseFloat(strings.ReplaceAll(t.s, "_", ""), 64)
		if err != nil {
			return nil, fmt.Errorf("number %q", t.s)
		}
		return cnum{v}, nil
	case 'r':
		p.pos++
		return cref{t.s}, nil
	case 'c':
		p.pos++
		return ccall{t.s}, nil
	case 'o':
		if t.s == "(" {
			p.pos++
			n, err := p.or()
			if err != nil {
				return nil, err
			}
			if _, ok := p.accept('o', ")"); !ok {
				return nil, fmt.Errorf("missing )")
			}
			return n, nil
		}
	}
	return nil, fmt.Errorf("unexpected %q", t.s)
}
