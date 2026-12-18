package l5x

import (
	"strings"
	"testing"
)

const overviewSrc = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="Ov" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="Ov">
<Tags>
<Tag Name="StartPB" TagType="Base" DataType="BOOL"/>
<Tag Name="Lamp" TagType="Base" DataType="BOOL"/>
<Tag Name="Exch_PC" TagType="Base" DataType="Exch_Data"/>
</Tags>
<Programs><Program Name="Main" MainRoutineName="Run"><Description><![CDATA[the machine]]></Description>
<Tags>
<Tag Name="Step" TagType="Base" DataType="SFC_STEP"/>
<Tag Name="Local" TagType="Base" DataType="DINT"/>
</Tags>
<Routines>
<Routine Name="Run" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Comment><![CDATA[************
 Starts the cycle
************]]></Comment><Text><![CDATA[XIC(StartPB)OTE(Lamp)JSR(Sub,0)JSR(Loop,0);]]></Text></Rung>
<Rung Number="1" Type="N"><Text><![CDATA[XIC(Step)MOV(Exch_PC.Req,Local);]]></Text></Rung>
</RLLContent></Routine>
<Routine Name="Sub" Type="ST"><STContent>
<Line Number="0">// ==== Fills the exchange ====</Line>
<Line Number="1">Exch_PC.Done := Local;</Line>
<Line Number="2">JSR(Loop);</Line>
</STContent></Routine>
<Routine Name="Loop" Type="ST"><STContent><Line Number="0">JSR(Sub);</Line></STContent></Routine>
<Routine Name="Alone" Type="ST"><STContent><Line Number="0">Local := 1;</Line></STContent></Routine>
</Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`

func TestOverviewText(t *testing.T) {
	f, err := Parse([]byte(overviewSrc))
	if err != nil {
		t.Fatal(err)
	}
	all, err := OverviewText(f, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(all, "Main: 4 routines, 2 tags, main Run — the machine") {
		t.Errorf("controller page:\n%s", all)
	}
	text, err := OverviewText(f, "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"  Run (RLL, 2 rungs) — Starts the cycle",
		"    Sub (ST, 3 lines) — Fills the exchange",
		"      Loop (ST, 1 lines)",
		"        Sub (ST, 3 lines) — see above", // a call back is not followed again
		"  Alone (ST, 1 lines)",
		"StartPB : BOOL —",
		"Lamp : BOOL —",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	// Inputs and outputs: StartPB is only read, Lamp only written; a step tag belongs to the chart.
	in, out, ex := between(text, "Read by the code", "Written by the code"), between(text, "Written by the code", "Exchange structures"), text[strings.Index(text, "Exchange structures"):]
	if !strings.Contains(in, "StartPB") || strings.Contains(in, "Step :") || strings.Contains(in, "Lamp") {
		t.Errorf("inputs:\n%s", in)
	}
	if !strings.Contains(out, "Lamp") || strings.Contains(out, "StartPB") {
		t.Errorf("outputs:\n%s", out)
	}
	if !strings.Contains(ex, "Exch_PC : Exch_Data — written by Main/Sub; read by Main/Run") {
		t.Errorf("exchanges:\n%s", ex)
	}
	if _, err := OverviewText(f, "Nope"); err == nil {
		t.Error("an unknown program is an error")
	}
}

func between(s, from, to string) string {
	i := strings.Index(s, from)
	j := strings.Index(s, to)
	if i < 0 || j < i {
		return ""
	}
	return s[i:j]
}

func TestDigestText(t *testing.T) {
	f, err := Parse([]byte(overviewSrc))
	if err != nil {
		t.Fatal(err)
	}
	text, err := DigestText(f, "Program:Main/Sub")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Program:Main/Sub (ST, 3 lines) — Fills the exchange",
		"Called by Run, Loop",
		"Calls Loop",
		"Exch_PC : Exch_Data (1) — read by Main/Run",
		"Local : DINT (1) — written by Main/Alone, Main/Run", // read here, written elsewhere
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "StartPB") {
		t.Errorf("a tag this routine does not use is not listed:\n%s", text)
	}
	if _, err := DigestText(f, "Program:Main/Nope"); err == nil {
		t.Error("an unknown routine is an error")
	}
}
