package l5x

import "testing"

// A multilingual project nests its documentation per language. Rung
// comments, tag descriptions and operand comments are read in the project's
// current language, else in the first one that says something.
func TestLocalizedDocumentation(t *testing.T) {
	const src = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="L" TargetType="Controller" ContainsContext="true" CurrentLanguage="fr-FR">
<Controller Use="Target" Name="L">
<Tags><Tag Name="M" TagType="Base" DataType="DINT">
<Description>
<LocalizedDescription Lang="en-US"><![CDATA[Motor]]></LocalizedDescription>
<LocalizedDescription Lang="fr-FR"><![CDATA[Moteur]]></LocalizedDescription>
</Description>
<Comments><Comment Operand=".0"><LocalizedComment Lang="it-IT"><![CDATA[Marcia]]></LocalizedComment></Comment></Comments>
</Tag></Tags>
<Programs><Program Name="P" MainRoutineName="R"><Routines><Routine Name="R" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Comment>
<LocalizedComment Lang="en-US"><![CDATA[Start]]></LocalizedComment>
<LocalizedComment Lang="fr-FR"><![CDATA[Marche
moteur]]></LocalizedComment>
</Comment><Text><![CDATA[XIC(M.0)OTE(M.1);]]></Text></Rung>
</RLLContent></Routine></Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`
	f, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	tag := f.Controller.Tags[0]
	rung := f.Controller.Programs[0].Routines[0].Rungs[0]
	for what, got := range map[string][2]string{
		"description":     {tag.Description, "Moteur"},
		"operand comment": {tag.Comments[".0"], "Marcia"},
		"rung comment":    {rung.Comment, "Marche\nmoteur"},
	} {
		if got[0] != got[1] {
			t.Errorf("%s = %q, want %q", what, got[0], got[1])
		}
	}
}
