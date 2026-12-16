package l5x

import (
	"reflect"
	"testing"
)

const xrefSrc = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="Xr" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="Xr">
<Tags>
<Tag Name="Motor" TagType="Base" DataType="DINT" Radix="Decimal" Constant="false" ExternalAccess="Read/Write"/>
</Tags>
<Programs>
<Program Name="A" MainRoutineName="Lad">
<Routines>
<Routine Name="Lad" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Text><![CDATA[XIC(Motor)OTE(Out);]]></Text></Rung>
<Rung Number="1" Type="N"><Text><![CDATA[XIC(Pump.Motor)XIC(Motor2)OTE(Out);]]></Text></Rung>
<Rung Number="2" Type="N"><Text><![CDATA[XIC(arr[MOTOR])OTE(Out);]]></Text></Rung>
<Rung Number="3" Type="N"><Text><![CDATA[XIC(\B.Motor)XIC(\C.Motor)OTE(Out);]]></Text></Rung>
</RLLContent></Routine>
<Routine Name="Txt" Type="ST"><STContent>
<Line Number="0">Out := 1;</Line>
<Line Number="1">IF Motor.Run THEN Out := 2; END_IF;</Line>
</STContent></Routine>
<Routine Name="Chart" Type="SFC"><SFCContent>
<Step ID="0" Operand="S[0]" InitialStep="true"/>
<Step ID="1" Operand="S[1]" InitialStep="false"/>
<Transition ID="2" Operand="T.0"><Condition><STContent><Line Number="0">Motor[3] &gt; 1</Line></STContent></Condition></Transition>
<DirectedLink FromID="0" ToID="2"/>
<DirectedLink FromID="2" ToID="1"/>
</SFCContent></Routine>
</Routines>
</Program>
<Program Name="B" MainRoutineName="Lad">
<Tags><Tag Name="Motor" TagType="Base" DataType="BOOL" Radix="Decimal" Constant="false" ExternalAccess="Read/Write"/></Tags>
<Routines>
<Routine Name="Lad" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Text><![CDATA[XIC(Motor)OTE(Out);]]></Text></Rung>
</RLLContent></Routine>
</Routines>
</Program>
</Programs>
</Controller>
</RSLogix5000Content>
`

func uses(t *testing.T, name, scope string) []string {
	t.Helper()
	f, err := Parse([]byte(xrefSrc))
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, u := range TagReferences(f, name, scope).Uses {
		out = append(out, u.Routine+" "+u.Where)
	}
	return out
}

// Operand-base word match: Motor, Motor.Run, Motor[3], arr[MOTOR] (any
// case) are uses; Pump.Motor (a member of another tag) and Motor2 are not.
// A controller tag is not searched in a program that declares its own of
// that name (it shadows it); a program tag is searched in its program only.
func TestTagReferences(t *testing.T) {
	// rung 3 names Motor only as a member (\B.Motor, \C.Motor): not the controller tag.
	want := []string{"A/Lad rung 0", "A/Lad rung 2", "A/Txt line 2", "A/Chart transition T.0"}
	if got := uses(t, "Motor", ""); !reflect.DeepEqual(got, want) {
		t.Errorf("controller tag\n got %v\nwant %v", got, want)
	}
	// B's own Motor: used in B, and as \B.Motor from A's rung 3 (not \C.Motor).
	if got := uses(t, "Motor", "Program:B"); !reflect.DeepEqual(got, []string{"A/Lad rung 3", "B/Lad rung 0"}) {
		t.Errorf("program tag = %v", got)
	}
	if got := uses(t, "Nope", ""); len(got) != 0 {
		t.Errorf("unknown tag = %v", got)
	}
}
