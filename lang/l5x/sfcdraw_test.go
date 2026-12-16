package l5x

import (
	"reflect"
	"testing"

	"github.com/joyautomation/nautilus/lang/sfc"
)

// A Logix SFC is drawn as the SFC model: branches and legs disappear into
// the transitions around them, the way Logix Designer's selection
// branches read.
func TestDrawSFCFoldsBranchesIntoTransitions(t *testing.T) {
	const src = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="Seq" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="Seq">
<Programs>
<Program Name="P" MainRoutineName="Chart">
<Routines>
<Routine Name="Chart" Type="SFC">
<SFCContent>
<Step ID="0" Operand="S[0]" InitialStep="true"/>
<Step ID="1" Operand="S[1]" InitialStep="false">
<Action ID="2" Operand="A[1]" Qualifier="PulseFallingEdge"><Body><STContent><Line Number="0">
x := 1;
</Line><Line Number="1">
y := 2;
</Line></STContent></Body></Action>
</Step>
<Step ID="3" Operand="S[2]" InitialStep="false"/>
<Transition ID="10" Operand="T.0"><Condition><STContent><Line Number="0">
go 
</Line></STContent></Condition></Transition>
<Transition ID="11" Operand="T.1"><Condition><STContent><Line Number="0">
a
</Line></STContent></Condition></Transition>
<Transition ID="12" Operand="T.2"><Condition><STContent><Line Number="0">
b
</Line></STContent></Condition></Transition>
<Branch ID="20" BranchType="Selection" BranchFlow="Diverge"><Leg ID="21"/><Leg ID="22"/></Branch>
<Branch ID="32" BranchType="Selection" BranchFlow="Converge"><Leg ID="30"/><Leg ID="31"/></Branch>
<DirectedLink FromID="0" ToID="10"/>
<DirectedLink FromID="10" ToID="1"/>
<DirectedLink FromID="1" ToID="20"/>
<DirectedLink FromID="21" ToID="11"/>
<DirectedLink FromID="22" ToID="12"/>
<DirectedLink FromID="11" ToID="30"/>
<DirectedLink FromID="12" ToID="31"/>
<DirectedLink FromID="32" ToID="3"/>
</SFCContent>
</Routine>
</Routines>
</Program>
</Programs>
</Controller>
</RSLogix5000Content>
`
	f, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	v, err := Draw(f, LadderOptions{Routine: "Program:P/Chart"})
	if err != nil {
		t.Fatal(err)
	}
	m, ok := v.(*sfc.Model)
	if !ok {
		t.Fatalf("Draw returned %T, want *sfc.Model", v)
	}
	if len(m.Steps) != 3 || !m.Steps[0].Initial || m.Steps[1].Initial {
		t.Errorf("steps = %+v", m.Steps)
	}
	if got := m.Steps[1].Actions; len(got) != 1 || got[0].Qualifier != "P0" || got[0].Target != "A[1]" {
		t.Errorf("step actions = %+v", got)
	}
	if len(m.Actions) != 1 || m.Actions[0].Body != "x := 1;\ny := 2;" {
		t.Errorf("actions = %+v", m.Actions)
	}
	type row struct {
		From, To []string
		Cond, K  string
	}
	var got []row
	for _, tr := range m.Trans {
		got = append(got, row{tr.From, tr.To, tr.Cond, tr.Kind})
	}
	want := []row{
		{[]string{"S[0]"}, []string{"S[1]"}, "go", "normal"},
		{[]string{"S[1]"}, []string{"S[2]"}, "a", "alt"},
		{[]string{"S[1]"}, []string{"S[2]"}, "b", "alt"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("transitions\n got %+v\nwant %+v", got, want)
	}
}

// Text boxes are notes, at the step they are attached to; a step tag's
// comment on the step's operand is one too. The project's current language
// wins over the others.
func TestSFCNotes(t *testing.T) {
	const src = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="N" TargetType="Controller" ContainsContext="true" CurrentLanguage="en-US">
<Controller Use="Target" Name="N">
<Programs><Program Name="P" MainRoutineName="C">
<Tags><Tag Name="S" TagType="Base" DataType="SFC_STEP" Dimensions="2"><Comments><Comment Operand="[1]"><![CDATA[Drop]]></Comment></Comments></Tag></Tags>
<Routines><Routine Name="C" Type="SFC"><SFCContent>
<Step ID="0" Operand="S[0]" InitialStep="true"/>
<Step ID="1" Operand="S[1]" InitialStep="false"/>
<TextBox ID="5"><Text><LocalizedText Lang="fr-FR"><![CDATA[Attendre]]></LocalizedText><LocalizedText Lang="en-US"><![CDATA[Wait

here]]></LocalizedText></Text></TextBox>
<TextBox ID="6"><Text><![CDATA[Free]]></Text></TextBox>
<Attachment FromID="5" ToID="0"/>
</SFCContent></Routine></Routines>
</Program></Programs>
</Controller>
</RSLogix5000Content>
`
	f, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Draw(f, LadderOptions{Routine: "Program:P/C"})
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	for _, c := range got.(*sfc.Model).Comments {
		notes = append(notes, c.At+"|"+c.Text)
	}
	want := []string{"st:S[0]|Wait\nhere", "|Free", "st:S[1]|Drop"}
	if !reflect.DeepEqual(notes, want) {
		t.Errorf("notes\n got %q\nwant %q", notes, want)
	}
}
