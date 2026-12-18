package l5x

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const aoiSrc = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="Ao" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="Ao">
<AddOnInstructionDefinitions>
<AddOnInstructionDefinition Name="Mover" Revision="1.0" ExecutePrescan="false" ExecutePostscan="false" ExecuteEnableInFalse="false">
<Parameters>
<Parameter Name="EnableIn" TagType="Base" DataType="BOOL" Usage="Input" Required="false" Visible="false"/>
<Parameter Name="EnableOut" TagType="Base" DataType="BOOL" Usage="Output" Required="false" Visible="false"/>
<Parameter Name="Go" TagType="Base" DataType="BOOL" Usage="Input" Required="true" Visible="true"><Description><![CDATA[start the move]]></Description></Parameter>
<Parameter Name="Done" TagType="Base" DataType="BOOL" Usage="Output" Required="true" Visible="true"/>
<Parameter Name="Speed" TagType="Base" DataType="REAL" Usage="Input" Required="false" Visible="true"/>
</Parameters>
<LocalTags>
<LocalTag Name="Step" DataType="DINT" ExternalAccess="None"/>
</LocalTags>
<Routines>
<Routine Name="Logic" Type="ST"><STContent>
<Line Number="0">Step := Step + 1;</Line>
<Line Number="1">Done := Go AND Step &gt; 3;</Line>
</STContent></Routine>
</Routines>
</AddOnInstructionDefinition>
</AddOnInstructionDefinitions>
<Tags>
<Tag Name="Exch" TagType="Base" DataType="DINT"/>
<Tag Name="Inst1" TagType="Base" DataType="Mover"/>
</Tags>
<Programs>
<Program Name="P" MainRoutineName="Lad">
<Tags><Tag Name="Inst2" TagType="Base" DataType="Mover"/></Tags>
<Routines>
<Routine Name="Lad" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Text><![CDATA[XIC(Exch.Done)OTE(Out);]]></Text></Rung>
<Rung Number="1" Type="N"><Text><![CDATA[OTL(Exch.Done);]]></Text></Rung>
<Rung Number="2" Type="N"><Text><![CDATA[XIC(Exch.Other)OTE(Out);]]></Text></Rung>
<Rung Number="3" Type="N"><Text><![CDATA[CPS(Exch,Copy,1);]]></Text></Rung>
<Rung Number="4" Type="N"><Text><![CDATA[XIC(Exch[1].Done)OTE(Out);]]></Text></Rung>
<Rung Number="5" Type="N"><Text><![CDATA[XIC(Start)Mover(Inst1,Start,Exch.Done);]]></Text></Rung>
</RLLContent></Routine>
<Routine Name="Txt" Type="ST"><STContent>
<Line Number="0">Exch.Done := 0;</Line>
<Line Number="1">// Mover(Nope, A, B);</Line>
<Line Number="2">Mover(Inst2,</Line>
<Line Number="3">  Start, Done2);</Line>
</STContent></Routine>
</Routines>
</Program>
</Programs>
</Controller>
</RSLogix5000Content>
`

func aoiFile(t *testing.T) *File {
	t.Helper()
	f, err := Parse([]byte(aoiSrc))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// A member's uses: the member itself, an element's member, and the whole
// tag, which reaches the member too. Another member is no use of it.
func TestTagReferencesMember(t *testing.T) {
	f := aoiFile(t)
	var got []string
	for _, u := range TagReferencesMember(f, "Exch", "", "Done").Uses {
		got = append(got, strings.Join([]string{u.Routine, u.Where, u.Access, u.Via}, "|"))
	}
	want := []string{
		"P/Lad|rung 0|read|",
		"P/Lad|rung 1|write|",
		"P/Lad|rung 3|read|whole tag",
		"P/Lad|rung 4|read|",
		"P/Lad|rung 5|write|",
		"P/Txt|line 1|write|",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("member uses\n got %q\nwant %q", got, want)
	}
}

func TestTagReferencesMemberPath(t *testing.T) {
	f := aoiFile(t)
	where := func(member string) string {
		var out []string
		for _, u := range TagReferencesMember(f, "Exch", "", member).Uses {
			out = append(out, strings.TrimPrefix(u.Where, "rung "))
		}
		return strings.Join(out, ",")
	}
	// A member with a dot in front, and one of an element: the whole-tag copy of rung 3 reaches both.
	if got := where(".Other"); got != "2,3" {
		t.Errorf("Other: %q", got)
	}
	if got := where("[1].Done"); got != "3,4" {
		t.Errorf("[1].Done: %q", got)
	}
	// Another element is not the whole tag of this one.
	if got := where("[7].Done"); got != "3" {
		t.Errorf("[7].Done: %q", got)
	}
}

// Inside an Add-On Instruction a name is a parameter or a local tag.
func TestTagReferencesInAOI(t *testing.T) {
	f := aoiFile(t)
	for name, want := range map[string]string{"Step": "line 1 read/write,line 2 read", "Go": "line 2 read", "Done": "line 2 write"} {
		var got []string
		for _, u := range TagReferences(f, name, "AOI:Mover").Uses {
			got = append(got, u.Where+" "+u.Access)
		}
		if s := strings.Join(got, ","); s != want {
			t.Errorf("%s in Mover: %q, want %q", name, s, want)
		}
	}
	if n := len(TagReferences(f, "Go", "").Uses); n != 0 {
		t.Errorf("a parameter is no controller tag: %d uses", n)
	}
}

func TestAOIText(t *testing.T) {
	text, err := AOIText(aoiFile(t), "mover")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"* Go : Input BOOL — start the move",
		"  Speed : Input REAL",
		"Step : DINT",
		"Inst1 (controller)", "Inst2 (Program:P)",
		"2 calls",
		"Program:P/Lad rung 5\n  instance Inst1\n  Go (Input) = Start\n  Done (Output) = Exch.Done",
		"Program:P/Txt line 3\n  instance Inst2\n  Go (Input) = Start\n  Done (Output) = Done2",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "Nope") {
		t.Errorf("a commented-out call is no call:\n%s", text)
	}
	if _, err := AOIText(aoiFile(t), "Nothing"); err == nil {
		t.Error("an unknown AOI is an error")
	}
}

func TestUnknownTagHint(t *testing.T) {
	f := aoiFile(t)
	if h := UnknownTagHint(f, "Go"); !strings.Contains(h, "a parameter of Mover") || !strings.Contains(h, `AOI:Mover`) {
		t.Errorf("parameter hint = %q", h)
	}
	if h := UnknownTagHint(f, "Step"); !strings.Contains(h, "a local tag of Mover") {
		t.Errorf("local tag hint = %q", h)
	}
	if h := UnknownTagHint(f, "Exch"); h != "" {
		t.Errorf("a tag needs no hint: %q", h)
	}
	if h := UnknownTagHint(f, "Nothing"); !strings.Contains(h, "no tag of the project") {
		t.Errorf("unknown = %q", h)
	}
}

func TestAOIScopeHint(t *testing.T) {
	f := aoiFile(t)
	if h := AOIScopeHint(f, "Mover", "go"); h != "" {
		t.Errorf("a parameter needs no hint: %q", h)
	}
	if h := AOIScopeHint(f, "Mover", "Exch"); !strings.Contains(h, "no parameter or local tag") || !strings.Contains(h, "Step") {
		t.Errorf("hint = %q", h)
	}
}

func TestTagReferencesAll(t *testing.T) {
	const src = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="Al" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="Al">
<Tags>
<Tag Name="Panel" TagType="Base" DataType="DINT"/>
<Tag Name="Start" TagType="Alias" AliasFor="Panel.0"/>
</Tags>
<Programs><Program Name="P" MainRoutineName="A"><Routines>
<Routine Name="A" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Text><![CDATA[XIC(Panel.1)OTE(O1);]]></Text></Rung>
<Rung Number="1" Type="N"><Text><![CDATA[XIC(Start)OTE(O2);]]></Text></Rung>
</RLLContent></Routine>
<Routine Name="B" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Text><![CDATA[XIC(Start)OTE(O3);]]></Text></Rung>
<Rung Number="1" Type="N"><Text><![CDATA[OTL(Panel);]]></Text></Rung>
</RLLContent></Routine>
</Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`
	f, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, u := range TagReferencesAll(f, "Panel", "").Uses {
		got = append(got, strings.Join([]string{u.Routine, u.Where, u.Via, u.Name}, "|"))
	}
	want := []string{"P/A|rung 0||", "P/A|rung 1|alias Start|Start", "P/B|rung 1||", "P/B|rung 0|alias Start|Start"}
	if strings.Join(got, ";") != strings.Join(want, ";") {
		t.Errorf("tag with an alias\n got %q\nwant %q", got, want)
	}
	got = nil
	for _, u := range TagReferencesAll(f, "Start", "").Uses {
		got = append(got, strings.Join([]string{u.Routine, u.Where, u.Via}, "|"))
	}
	// Panel.1 is another bit than Panel.0; the whole-tag OTL(Panel) reaches it.
	want = []string{"P/A|rung 1|", "P/B|rung 0|", "P/B|rung 1|target Panel.0"}
	if strings.Join(got, ";") != strings.Join(want, ";") {
		t.Errorf("alias with its target\n got %q\nwant %q", got, want)
	}
}

// A call from a function block diagram: the pins and what is wired to them.
func TestAOICallFromFBD(t *testing.T) {
	const src = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="Fb" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="Fb">
<AddOnInstructionDefinitions>
<AddOnInstructionDefinition Name="Gate" Revision="1.0">
<Parameters>
<Parameter Name="EnableIn" TagType="Base" DataType="BOOL" Usage="Input" Required="false" Visible="false"/>
<Parameter Name="In" TagType="Base" DataType="BOOL" Usage="Input" Required="true" Visible="true"/>
<Parameter Name="Hold" TagType="Base" DataType="BOOL" Usage="Input" Required="false" Visible="true"/>
<Parameter Name="Out" TagType="Base" DataType="BOOL" Usage="Output" Required="false" Visible="true"/>
</Parameters>
<Routines/>
</AddOnInstructionDefinition>
</AddOnInstructionDefinitions>
<Tags><Tag Name="G1" TagType="Base" DataType="Gate"/></Tags>
<Programs><Program Name="P" MainRoutineName="Wire"><Routines>
<Routine Name="Wire" Type="FBD"><FBDContent SheetSize="Letter - 8.5 x 11 in" SheetOrientation="Landscape">
<Sheet Number="1">
<IRef ID="0" X="40" Y="40" Operand="Start" HideDesc="false"/>
<AddOnInstruction Name="Gate" ID="1" X="140" Y="40" Operand="G1" VisiblePins="In Hold Out" HideDesc="false"/>
<ORef ID="2" X="340" Y="40" Operand="Lamp" HideDesc="false"/>
<Wire FromID="0" ToID="1" ToParam="in"/>
<Wire FromID="1" FromParam="OUT" ToID="2"/>
</Sheet>
</FBDContent></Routine>
</Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`
	f, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	text, err := AOIText(f, "Gate")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1 calls", "Program:P/Wire sheet 1\n  instance G1\n  In (Input) = Start\n", "Out (Output) = Lamp", "not wired: Hold"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
}

// A list is made ready by Present: what writes, the name to mark, the label,
// the groups and the summary, the same for every interface that shows it.
func TestTagRefsPresent(t *testing.T) {
	const src = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="Pr" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="Pr">
<Tags>
<Tag Name="Panel" TagType="Base" DataType="DINT"/>
<Tag Name="Start" TagType="Alias" AliasFor="Panel.0"/>
</Tags>
<Programs><Program Name="P" MainRoutineName="A"><Routines>
<Routine Name="A" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Text><![CDATA[XIC(Panel.1)OTE(O1);]]></Text></Rung>
<Rung Number="1" Type="N"><Text><![CDATA[XIC(Start)OTE(O2);]]></Text></Rung>
</RLLContent></Routine>
<Routine Name="B" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Text><![CDATA[OTL(Panel);]]></Text></Rung>
<Rung Number="1" Type="N"><Text><![CDATA[ZZZ(Panel);]]></Text></Rung>
</RLLContent></Routine>
</Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`
	f, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	all := TagReferencesAll(f, "Panel", "").Present(false)
	if all.Summary != "4 uses in 2 routines" || len(all.Groups) != 2 || all.Groups[0].Routine != "P/A" || len(all.Groups[0].Uses) != 2 {
		t.Errorf("summary %q, groups %+v", all.Summary, all.Groups)
	}
	var marks []string
	for _, u := range all.Uses {
		// an alias use is led by its route in the label
		marks = append(marks, fmt.Sprintf("%s:%s:%s:%v", u.Where, u.Mark, u.Does, strings.HasPrefix(u.Label, "(alias")))
	}
	want := []string{"rung 0:Panel:reads:false", "rung 1:Start:reads:true", "rung 0:Panel:writes:false", "rung 1:Panel:direction not known:false"}
	if strings.Join(marks, "|") != strings.Join(want, "|") {
		t.Errorf("uses\n got %q\nwant %q", marks, want)
	}
	only := TagReferencesAll(f, "Panel", "").Present(true)
	if only.Summary != "2 of 4 uses write it (or may)" || len(only.Groups) != 1 || only.Groups[0].Routine != "P/B" {
		t.Errorf("writes only: %q %+v", only.Summary, only.Groups)
	}
	for _, u := range only.Uses {
		if !u.Writes {
			t.Errorf("a read in the writes-only list: %+v", u)
		}
	}
	if none := TagReferencesAll(f, "Nope", "").Present(false); !strings.Contains(none.Summary, "no use found") {
		t.Errorf("no use: %q", none.Summary)
	}
}
