package l5x

import (
	"regexp"
	"slices"
	"strings"
)

// Who reads and who writes. A flow is one instruction or ST statement: the
// names it computes from (reads), the conditions it happens under (conds)
// and the names it stores into (writes). unknown holds the operands of an
// instruction whose direction is not tabled here.
type flow struct {
	reads, conds, writes, unknown []string
}

// The operand positions each instruction stores into. An instruction in
// neither this table nor readOnly is reported as unknown, never guessed.
var writeOperands = map[string][]int{
	"OTE": {0}, "OTL": {0}, "OTU": {0}, "CLR": {0}, "CPT": {0},
	"MOV": {1}, "COP": {1}, "CPS": {1}, "FLL": {1}, "NOT": {1}, "NEG": {1},
	"SQR": {1}, "SQRT": {1}, "ABS": {1}, "TOD": {1}, "FRD": {1}, "TRN": {1},
	"DEG": {1}, "RAD": {1}, "SIN": {1}, "COS": {1}, "TAN": {1}, "ASN": {1},
	"ACS": {1}, "ATN": {1}, "LN": {1}, "LOG": {1}, "DTOS": {1}, "STOD": {1},
	"RTOS": {1}, "STOR": {1}, "UPPER": {1}, "LOWER": {1},
	"ADD": {2}, "SUB": {2}, "MUL": {2}, "DIV": {2}, "MOD": {2}, "AND": {2},
	"OR": {2}, "XOR": {2}, "XPY": {2}, "MVM": {2}, "BTD": {2}, "SWPB": {2},
	"CONCAT": {2}, "SIZE": {2},
	"MID": {3}, "DELETE": {3}, "INSERT": {3}, "GSV": {3},
	"TON": {0}, "TOF": {0}, "RTO": {0}, "CTU": {0}, "CTD": {0}, "RES": {0},
	"ONS": {0}, "OSR": {0, 1}, "OSF": {0, 1}, "MSG": {0},
	"FFL": {1, 2}, "LFL": {1, 2}, "FFU": {1, 2}, "LFU": {1, 2},
}

var readOnly = map[string]bool{
	"XIC": true, "XIO": true, "EQU": true, "NEQ": true, "GRT": true, "GEQ": true,
	"LES": true, "LEQ": true, "LIM": true, "MEQ": true, "CMP": true, "EQ": true,
	"NE": true, "GT": true, "GE": true, "LT": true, "LE": true, "AFI": true,
	"NOP": true, "MCR": true, "TND": true, "SSV": true, "SFR": true,
	"SFP": true, "JMP": true, "LBL": true, "UID": true, "UIE": true,
}

// A tag of another program, \Program.Name, is carried as one identifier.
var remoteName = regexp.MustCompile(`\\([A-Za-z0-9_]+)\.([A-Za-z0-9_]+)`)

const remoteMark, remoteSep = "zzR0_", "_zzR1_"

func encodeRemote(s string) string {
	return remoteName.ReplaceAllString(s, remoteMark+"${1}"+remoteSep+"${2}")
}

// operandNames splits one operand into the name it designates and the
// other names it needs (indexes, expression terms).
func operandNames(a string) (base string, others []string) {
	var all []string
	scanOperand(a, func(kind byte, s string) {
		if kind == 't' {
			all = append(all, s)
		}
	})
	if len(all) > 0 && strings.HasPrefix(strings.TrimSpace(a), all[0]) {
		return all[0], all[1:]
	}
	return "", all
}

// names is every tag name in a piece of code.
func names(s string) []string {
	base, others := operandNames(" " + s)
	if base != "" {
		others = append(others, base)
	}
	return others
}

// instrFlow is one instruction's flow, without the rung's conditions.
func instrFlow(f *File, mnemonic string, args []string) flow {
	var out flow
	m := strings.ToUpper(mnemonic)
	// role: 'r' read, 'w' write, 'b' both, 'u' unknown, 0 not a tag
	role := func(int) byte { return 'u' }
	if aoi := findAOI(f, mnemonic); aoi != nil {
		roles := []byte{'b'}
		for _, p := range aoi.Parameters {
			if !p.Required {
				continue
			}
			switch p.Usage {
			case "Input":
				roles = append(roles, 'r')
			case "Output":
				roles = append(roles, 'w')
			default:
				roles = append(roles, 'b')
			}
		}
		role = func(i int) byte {
			if i < len(roles) {
				return roles[i]
			}
			return 'u'
		}
	} else if m == "JSR" {
		// JSR(routine, number of inputs, inputs..., returns...)
		n := 0
		if len(args) > 1 {
			for _, c := range args[1] {
				if c >= '0' && c <= '9' {
					n = n*10 + int(c-'0')
				}
			}
		}
		role = func(i int) byte {
			switch {
			case i < 2:
				return 0
			case i < 2+n:
				return 'r'
			}
			return 'w'
		}
	} else if w, ok := writeOperands[m]; ok {
		role = func(i int) byte {
			if slices.Contains(w, i) {
				return 'w'
			}
			return 'r'
		}
	} else if readOnly[m] {
		role = func(int) byte { return 'r' }
	}
	// Instructions that update their operand in place read it too.
	inPlace := slices.Contains([]string{"TON", "TOF", "RTO", "CTU", "CTD", "ONS", "OSR", "OSF", "MSG", "FFL", "LFL", "FFU", "LFU"}, m)
	for i, a := range args {
		if slices.Contains(notTag[m], i) {
			continue
		}
		r := role(i)
		base, others := operandNames(a)
		out.reads = append(out.reads, others...)
		if base == "" || r == 0 {
			continue
		}
		switch r {
		case 'r':
			out.reads = append(out.reads, base)
		case 'w':
			out.writes = append(out.writes, base)
			if inPlace {
				out.reads = append(out.reads, base)
			}
		case 'b':
			out.reads = append(out.reads, base)
			out.writes = append(out.writes, base)
		default:
			out.unknown = append(out.unknown, base)
		}
	}
	return out
}

// rungFlows: a rung's contacts and comparisons condition every
// instruction on it that stores something.
func rungFlows(f *File, text string) []flow {
	terms, err := ParseRung(encodeRemote(text))
	if err != nil {
		return nil
	}
	var conds []string
	var flows []flow
	var walk func([]Term)
	walk = func(ts []Term) {
		for _, t := range ts {
			for _, leg := range t.Legs {
				walk(leg)
			}
			if t.Instr == nil {
				continue
			}
			fl := instrFlow(f, t.Instr.Mnemonic, t.Instr.Args)
			if readOnly[strings.ToUpper(t.Instr.Mnemonic)] {
				conds = append(conds, fl.reads...)
				continue
			}
			flows = append(flows, fl)
		}
	}
	walk(terms)
	for i := range flows {
		flows[i].conds = conds
	}
	return append(flows, flow{conds: conds})
}

var (
	stBlockComment = regexp.MustCompile(`\(\*.*?\*\)|/\*.*?\*/`)
	stCall         = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	stAssign       = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*(?:\[[^\]]*\]|\.[A-Za-z0-9_]+)*)\s*:=`)
)

// stFlows reads structured text statement by statement. A statement split
// over several lines is only as good as the piece given.
func stFlows(f *File, text string) []flow {
	text = stBlockComment.ReplaceAllString(text, " ")
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		l, _, _ = strings.Cut(l, "//")
		lines = append(lines, l)
	}
	var out []flow
	for _, s := range strings.Split(encodeRemote(strings.Join(lines, "\n")), ";") {
		// Calls that store into an operand come out first.
		for from := 0; ; {
			loc := stCall.FindStringSubmatchIndex(s[from:])
			if loc == nil {
				break
			}
			name := s[from+loc[2] : from+loc[3]]
			open := from + loc[1]
			_, writes := writeOperands[strings.ToUpper(name)]
			if findAOI(f, name) == nil && (!writes || exprWords[strings.ToUpper(name)]) && !strings.EqualFold(name, "JSR") {
				from = open
				continue
			}
			p := &rungParser{src: s, pos: open}
			args, err := p.args()
			if err != nil {
				from = open
				continue
			}
			out = append(out, instrFlow(f, name, args))
			start := from + loc[2]
			s = s[:start] + " " + s[p.pos:]
			from = start
		}
		var fl flow
		if m := stAssign.FindStringSubmatchIndex(s); m != nil {
			base, others := operandNames(s[m[2]:m[3]])
			if base != "" {
				fl.writes = []string{base}
			}
			fl.reads = append(fl.reads, others...)
			fl.reads = append(append(fl.reads, names(s[:m[2]])...), names(s[m[1]:])...)
		} else {
			fl.reads = names(s)
		}
		out = append(out, fl)
	}
	return out
}

func unitFlows(f *File, u codeUnit) []flow {
	switch u.kind {
	case "rung":
		return rungFlows(f, u.text)
	case "line", "action":
		return stFlows(f, u.text)
	case "transition":
		return []flow{{conds: names(encodeRemote(u.text))}}
	case "step":
		base, _ := operandNames(u.text)
		return []flow{{writes: []string{base}}}
	case "fbd":
		base, others := operandNames(u.text)
		fl := flow{reads: others}
		if base != "" {
			if u.fbdAccess != "write" {
				fl.reads = append(fl.reads, base)
			}
			if u.fbdAccess != "read" {
				fl.writes = []string{base}
			}
		}
		return []flow{fl}
	}
	return nil
}

// accessOf says what flows do with name: "read", "write", "read/write",
// "?" for an untabled instruction, "" when they do not mention it.
func accessOf(flows []flow, name string) string {
	has := func(l []string) bool {
		return slices.ContainsFunc(l, func(s string) bool { return strings.EqualFold(s, name) })
	}
	var r, w, u bool
	for _, fl := range flows {
		r = r || has(fl.reads) || has(fl.conds)
		w = w || has(fl.writes)
		u = u || has(fl.unknown)
	}
	switch {
	case r && w:
		return "read/write"
	case w:
		return "write"
	case r:
		return "read"
	case u:
		return "?"
	}
	return ""
}
