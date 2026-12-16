package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/joyautomation/nautilus/lang/l5x"
)

// An agent's session: handshake, tool list, then reading a project. The
// notification gets no answer, and a bad routine is a tool error the agent
// can read, not a protocol failure.
func TestLogixMCPSession(t *testing.T) {
	const src = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="M" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="M">
<Tags><Tag Name="Level" TagType="Base" DataType="REAL" Radix="Float" Constant="false" ExternalAccess="Read/Write"><Description><![CDATA[Tank level]]></Description></Tag></Tags>
<Programs><Program Name="P" MainRoutineName="Main"><Routines>
<Routine Name="Main" Type="RLL"><RLLContent><Rung Number="0" Type="N"><Comment><![CDATA[start]]></Comment><Text><![CDATA[XIC(Level)JSR(Sub,0);]]></Text></Rung></RLLContent></Routine>
<Routine Name="Sub" Type="ST"><STContent><Line Number="0">Level := 1.0;</Line></STContent></Routine>
</Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`
	f, err := l5x.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	call := func(id int, name string, args map[string]string) string {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		return string(b)
	}
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		call(3, "project", nil),
		call(4, "routine", map[string]string{"ref": "Program:P/Main"}),
		call(5, "search_tags", map[string]string{"query": "tank"}),
		call(6, "tag_uses", map[string]string{"tag": "Level"}),
		call(7, "calls", map[string]string{"ref": "Program:P/Sub"}),
		call(8, "routine", map[string]string{"ref": "Program:P/Nope"}),
		call(9, "routine", map[string]string{"ref": "Program:P/Main, Program:P/Sub"}),
		call(10, "tag", map[string]string{"tag": "Level"}),
		call(11, "search_code", map[string]string{"query": "level :="}),
		`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"trace","arguments":{"tag":"Level","depth":3}}}`,
	}, "\n")
	var out bytes.Buffer
	if err := serveMCP(strings.NewReader(in), &out, f, "nowhere.jsonl"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 12 {
		t.Fatalf("%d answers, want 12 (none to the notification):\n%s", len(lines), out.String())
	}
	for i, want := range [][]string{
		{`"protocolVersion":"2025-06-18"`},
		{`"tag_uses"`, `"search_tags"`},
		{`Program:P/Main (RLL)`, `Program:P/Sub (ST)`},
		{`rung 0`, `// start`, `XIC(Level)JSR(Sub,0);`},
		{`Level : REAL (controller) Tank level`},
		{`2 uses`, `Program:P/Sub line 1`},
		{`Program:P/Main -` + "\\u003e" + ` Program:P/Sub`},
		{`"isError":true`, `no routine matches`},
		{`rung 0`, `Level := 1.0;`},
		{`Level : REAL (controller)`, `Tank level`},
		{`1 places match`, `Program:P/Sub line 1`},
		{`downstream`, `no link found`, `3 steps`},
	} {
		for _, w := range want {
			if !strings.Contains(lines[i], w) {
				t.Errorf("answer %d is missing %q: %s", i+1, w, lines[i])
			}
		}
	}
}
