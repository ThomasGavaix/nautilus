package l5x

import (
	"strings"
	"testing"
)

const sfcStateSrc = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="Sf" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="Sf">
<Programs><Program Name="P" MainRoutineName="Chart"><Routines>
<Routine Name="Chart" Type="SFC"><SFCContent>
<Step ID="0" Operand="S[0]" InitialStep="true"/>
<Step ID="1" Operand="S[1]" InitialStep="false"/>
<Step ID="2" Operand="S[2]" InitialStep="false"/>
<Transition ID="3" Operand="T.0"><Condition><STContent><Line Number="0">Go &amp; (Level &gt; 5 or Manual) &amp; not Fault</Line></STContent></Condition></Transition>
<Transition ID="4" Operand="T.1"><Condition><STContent><Line Number="0">//wait for the timer</Line><Line Number="1">Tmr.DN</Line></STContent></Condition></Transition>
<DirectedLink FromID="0" ToID="3"/>
<DirectedLink FromID="3" ToID="1"/>
<DirectedLink FromID="1" ToID="4"/>
<DirectedLink FromID="4" ToID="2"/>
</SFCContent></Routine>
</Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`

func liveOf(values map[string]float64) Lookup {
	return func(program, operand string) (float64, bool) {
		v, ok := values[program+"|"+operand]
		return v, ok
	}
}

func TestSFCTextWithoutController(t *testing.T) {
	f, err := Parse([]byte(sfcStateSrc))
	if err != nil {
		t.Fatal(err)
	}
	text, err := SFCText(f, "Program:P/Chart", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"no live values", "S[0] (initial)", "entered by T.0", "T.0 -> S[1] when Go & (Level > 5 or Manual) & not Fault", "T.1 -> S[2] when Tmr.DN"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if _, err := SFCText(f, "Program:P/Nope", nil); err == nil {
		t.Error("an unknown routine is an error")
	}
}

// The active step, how long it has been, and what holds its transition.
func TestSFCTextLive(t *testing.T) {
	f, _ := Parse([]byte(sfcStateSrc))
	values := map[string]float64{"P|S[0].X": 1, "P|S[0].T": 2500, "P|Go": 1, "P|Level": 3, "P|Manual": 0, "P|Fault": 0}
	text, err := SFCText(f, "Program:P/Chart", liveOf(values))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"live: 1 active", "S[0] (initial)  ACTIVE for 2.5 s", "false, held by Level > 5 [Level=3]; Manual = 0"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "now: ") && strings.Count(text, "now: ") != 1 {
		t.Errorf("only the active step's transition is evaluated:\n%s", text)
	}
	values["P|Level"] = 7
	if text, _ = SFCText(f, "Program:P/Chart", liveOf(values)); !strings.Contains(text, "TRUE: it fires") {
		t.Errorf("Level 7 fires:\n%s", text)
	}
	values["P|Fault"] = 1
	if text, _ = SFCText(f, "Program:P/Chart", liveOf(values)); !strings.Contains(text, "not Fault") || !strings.Contains(text, "must be false") {
		t.Errorf("a fault holds it:\n%s", text)
	}
}

func TestConditionPrecedenceAndUnknowns(t *testing.T) {
	val := func(m map[string]float64) func(string) (float64, bool) {
		return func(n string) (float64, bool) { v, ok := m[n]; return v, ok }
	}
	for _, c := range []struct {
		src  string
		vals map[string]float64
		want float64
		ok   bool
	}{
		{"a & b or c", map[string]float64{"a": 0, "b": 1, "c": 1}, 1, true},
		{"a and (b or c)", map[string]float64{"a": 0, "b": 1, "c": 1}, 0, true},
		{"a xor b", map[string]float64{"a": 1, "b": 1}, 0, true},
		{"x + 2 * 3 = 8", map[string]float64{"x": 2}, 1, true},
		{"x <> 3 & y >= 2", map[string]float64{"x": 1, "y": 2}, 1, true},
		{"-1 < x", map[string]float64{"x": 0}, 1, true},
		{"a & ABS(b) > 0", map[string]float64{"a": 0}, 0, true}, // a false decides, the call need not be computed
		{"a & b", map[string]float64{"a": 1}, 0, false},         // b has no value
		{"a or TRUE", map[string]float64{}, 1, true},
		{"R060_G[2].DN & \\Other.Tag", map[string]float64{"R060_G[2].DN": 1, "\\Other.Tag": 1}, 1, true},
	} {
		n, err := parseCondition(c.src)
		if err != nil {
			t.Errorf("%q: %v", c.src, err)
			continue
		}
		if v, ok := n.eval(val(c.vals)); v != c.want || ok != c.ok {
			t.Errorf("%q = %v,%v, want %v,%v", c.src, v, ok, c.want, c.ok)
		}
	}
	for _, bad := range []string{"", "a &", "(a", "a b", "a # b"} {
		if _, err := parseCondition(bad); err == nil {
			t.Errorf("%q should not parse", bad)
		}
	}
}
