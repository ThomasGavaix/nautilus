package l5x

import (
	"strings"
	"testing"
)

const flowSrc = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="Fl" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="Fl">
<Tags>
<Tag Name="Raw" TagType="Base" DataType="DINT"/>
<Tag Name="Buf" TagType="Base" DataType="DINT"/>
<Tag Name="Out" TagType="Base" DataType="DINT"/>
<Tag Name="Run" TagType="Base" DataType="BOOL"/>
<Tag Name="Idx" TagType="Base" DataType="DINT"/>
<Tag Name="Odd" TagType="Base" DataType="DINT"/>
<Tag Name="Delays" TagType="Base" DataType="TIMER" Dimensions="2"><Data Format="Decorated"><Array DataType="TIMER" Dimensions="2">
<Element Index="[0]"><Structure DataType="TIMER"><DataValueMember Name="PRE" DataType="DINT" Value="100"/></Structure></Element>
<Element Index="[1]"><Structure DataType="TIMER"><DataValueMember Name="PRE" DataType="DINT" Value="2000"/></Structure></Element>
</Array></Data></Tag>
</Tags>
<Programs><Program Name="P" MainRoutineName="Lad"><Routines>
<Routine Name="Lad" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Comment><![CDATA[copy the sample]]></Comment><Text><![CDATA[XIC(Run)CPS(Raw,Buf,1);]]></Text></Rung>
<Rung Number="1" Type="N"><Text><![CDATA[ZZZ(Odd);]]></Text></Rung>
</RLLContent></Routine>
<Routine Name="Txt" Type="ST"><STContent>
<Line Number="0">Out[Idx] := Buf + 1; // Run</Line>
</STContent></Routine>
</Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`

func flowFile(t *testing.T) *File {
	t.Helper()
	f, err := Parse([]byte(flowSrc))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestTagAccess(t *testing.T) {
	f := flowFile(t)
	for tag, want := range map[string]string{
		"Raw": "read", "Buf": "write,read", "Run": "read,", "Out": "write", "Idx": "read", "Odd": "?",
	} {
		var got []string
		for _, u := range TagReferences(f, tag, "").Uses {
			got = append(got, u.Access)
		}
		if s := strings.Join(got, ","); s != want {
			t.Errorf("%s: access %q, want %q", tag, s, want)
		}
	}
}

func TestTrace(t *testing.T) {
	f := flowFile(t)
	down, err := TraceText(f, "Raw", "", false, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"  -> Buf  [Program:P/Lad rung 0]", "    -> Out  [Program:P/Txt line 1]"} {
		if !strings.Contains(down, want) {
			t.Errorf("downstream is missing %q:\n%s", want, down)
		}
	}
	up, err := TraceText(f, "Buf", "", true, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(up, "<- Raw  [") || !strings.Contains(up, "<- Run (condition)") {
		t.Errorf("upstream:\n%s", up)
	}
	if _, err := TraceText(f, "Nope", "", false, 1); err == nil {
		t.Error("unknown tag traced")
	}
}

func TestTagTextAndSearchCode(t *testing.T) {
	f := flowFile(t)
	s, err := TagText(f, "delays", "", "[1].pre")
	if err != nil || !strings.Contains(s, "saved value[1].pre: 2000") {
		t.Errorf("tag = %q, %v", s, err)
	}
	if _, err := TagText(f, "Delays", "", "[9]"); err == nil {
		t.Error("element out of range accepted")
	}
	hits, total := SearchCode(f, "COPY  the sample", 10)
	if total != 1 || hits[0].Where != "rung 0" {
		t.Errorf("comment search = %d %v", total, hits)
	}
	if _, total := SearchCode(f, "cps(raw", 10); total != 1 {
		t.Errorf("code search = %d", total)
	}
}
