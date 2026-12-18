package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	if err := serveMCP(strings.NewReader(in), &out, f, "nowhere.jsonl", newLiveSource("http://127.0.0.1:1")); err != nil {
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

// The values and sfc tools read a running controller: a program tag is
// found without its program prefix, and an SFC says which step is active
// and what holds its transition. With no controller they say so.
func TestLogixMCPLive(t *testing.T) {
	const src = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="M" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="M">
<Programs><Program Name="Pgm" MainRoutineName="Seq"><Routines>
<Routine Name="Seq" Type="SFC"><SFCContent>
<Step ID="0" Operand="S[0]" InitialStep="true"/>
<Step ID="1" Operand="S[1]" InitialStep="false"/>
<Transition ID="2" Operand="T.0"><Condition><STContent><Line Number="0">Ready &amp; Level &gt; 5</Line></STContent></Condition></Transition>
<DirectedLink FromID="0" ToID="2"/>
<DirectedLink FromID="2" ToID="1"/>
</SFCContent></Routine>
</Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`
	f, err := l5x.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/state" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"tags":{"Pgm_S":[{"X":true,"T":4200},{"X":false,"T":0}],"Pgm_Ready":true,"Pgm_Level":3.5,"Pgm_Exch":{"done":false,"id":7},"Plant":12},"quality":{"Pgm_Level":"uncertain"}}`)
	}))
	defer srv.Close()
	live := newLiveSource(srv.URL)

	got, err := mcpCall(f, "", live, "values", map[string]string{"tags": "Exch, Level, Plant, Nope, *Ready"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Pgm_Exch.done = 0", "Pgm_Exch.id = 7", "Pgm_Level = 3.5 (quality not good", "Plant = 12", "Pgm_Ready = 1", "nothing found for: Nope"} {
		if !strings.Contains(got, want) {
			t.Errorf("values: missing %q in\n%s", want, got)
		}
	}

	got, err = mcpCall(f, "", live, "sfc", map[string]string{"ref": "Program:Pgm/Seq"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"live: 1 active", "S[0] (initial)  ACTIVE for 4.2 s", "false, held by Level > 5 [Level=3.5]"} {
		if !strings.Contains(got, want) {
			t.Errorf("sfc: missing %q in\n%s", want, got)
		}
	}

	down := newLiveSource("http://127.0.0.1:1")
	if _, err := mcpCall(f, "", down, "values", map[string]string{"tags": "Level"}); err == nil || !strings.Contains(err.Error(), "no controller answers") {
		t.Errorf("values without a controller: %v", err)
	}
	got, err = mcpCall(f, "", down, "sfc", map[string]string{"ref": "Program:Pgm/Seq"})
	if err != nil || !strings.Contains(got, "no controller answers") || !strings.Contains(got, "S[0] (initial)") {
		t.Errorf("sfc without a controller still reads the chart: %v\n%s", err, got)
	}
}

// A tag that changes in the journal while no code writes it is written from
// outside; one the code writes needs no note.
func TestLogixMCPExternalWriter(t *testing.T) {
	const src = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="M" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="M">
<Tags><Tag Name="Local" TagType="Base" DataType="DINT"/></Tags>
<Programs><Program Name="Pgm" MainRoutineName="Main"><Tags><Tag Name="Exch" TagType="Base" DataType="DINT"/></Tags><Routines>
<Routine Name="Main" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Text><![CDATA[XIC(Exch.done)OTE(Local);]]></Text></Rung>
<Rung Number="1" Type="N"><Text><![CDATA[MOV(1,Local);]]></Text></Rung>
</RLLContent></Routine>
</Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`
	f, err := l5x.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(t.TempDir(), "changes.jsonl")
	lines := []string{
		`{"t":"2026-12-16T10:00:00+01:00","note":"recording started"}`,
		`{"t":"2026-12-16T10:00:01+01:00","tag":"Pgm_Exch.done","v":1}`,
		`{"t":"2026-12-16T10:00:02+01:00","tag":"Pgm_Exch.done","from":1,"v":0}`,
		`{"t":"2026-12-16T10:00:05+01:00","tag":"Pgm_Exch.done","from":0,"v":1}`,
		`{"t":"2026-12-16T10:00:06+01:00","tag":"Pgm_Exch.other","from":0,"v":1}`,
		`{"t":"2026-12-16T10:00:07+01:00","tag":"Local","from":0,"v":1}`,
	}
	if err := os.WriteFile(journal, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := tagUsesText(f, journal, "Exch", "", "done", false)
	if !strings.Contains(got, "no direct write in the code, yet the journal saw it change 2 times (10:00:02 to 10:00:05): Pgm_Exch.done (2)") {
		t.Errorf("member note:\n%s", got)
	}
	if got := tagUsesText(f, journal, "Exch", "", "", false); !strings.Contains(got, "change 3 times") {
		t.Errorf("whole tag note:\n%s", got)
	}
	if got := tagUsesText(f, journal, "Local", "", "", false); strings.Contains(got, "no direct write in the code") {
		t.Errorf("a tag the code writes needs no note:\n%s", got)
	}
	if got := tagUsesText(f, "nowhere.jsonl", "Exch", "", "done", false); strings.Contains(got, "journal") {
		t.Errorf("no journal, no note:\n%s", got)
	}
}

func TestCallsText(t *testing.T) {
	calls := []l5x.Call{
		{From: "Program:P/Main", To: "Program:P/A"},
		{From: "Program:P/Main", To: "Program:P/B"},
		{From: "Program:P/A", To: "Program:P/C"},
	}
	got := callsText(calls, "")
	if !strings.Contains(got, "Program:P/Main -> A, B\n") || !strings.Contains(got, "Program:P/A -> C\n") {
		t.Errorf("one line per caller:\n%s", got)
	}
	if got := callsText(calls, "Program:P/A"); got != "Program:P/A -> Program:P/C\nProgram:P/Main -> Program:P/A" {
		t.Errorf("one routine:\n%s", got)
	}
	if got := callsText(nil, ""); got != "no JSR call found" {
		t.Errorf("no call: %q", got)
	}
}

// An alias is used where its target is, and its target where it is.
func TestLogixMCPAliases(t *testing.T) {
	const src = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="M" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="M">
<Tags>
<Tag Name="Panel" TagType="Base" DataType="DINT"/>
<Tag Name="PanelStart" TagType="Alias" AliasFor="Panel.0"/>
<Tag Name="PanelAlarm" TagType="Alias" AliasFor="Panel.Alarm.31"/>
<Tag Name="ShortStart" TagType="Alias" AliasFor="PanelStart"/>
<Tag Name="Unused" TagType="Alias" AliasFor="Panel.5"/>
</Tags>
<Programs><Program Name="P" MainRoutineName="Main"><Routines>
<Routine Name="Main" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Text><![CDATA[XIC(PanelStart)OTE(Out);]]></Text></Rung>
<Rung Number="1" Type="N"><Text><![CDATA[OTE(PanelAlarm);]]></Text></Rung>
<Rung Number="2" Type="N"><Text><![CDATA[XIC(ShortStart)OTE(Out2);]]></Text></Rung>
<Rung Number="3" Type="N"><Text><![CDATA[XIC(Panel.Run)OTE(Out3);]]></Text></Rung>
</RLLContent></Routine>
</Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`
	f, err := l5x.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	got := tagUsesText(f, "nowhere.jsonl", "Panel", "", "", false)
	for _, want := range []string{
		"via alias PanelStart (-> Panel.0): 1 uses", "Program:P/Main rung 0 [read] (alias PanelStart)",
		"via alias PanelAlarm (-> Panel.Alarm.31): 1 uses", "(alias PanelAlarm)",
		"via alias ShortStart (-> PanelStart): 1 uses", // an alias of an alias
		"aliases never used: Unused",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("tag: missing %q in\n%s", want, got)
		}
	}
	// A member asked for keeps the aliases of that member only.
	got = tagUsesText(f, "nowhere.jsonl", "Panel", "", "Alarm", false)
	if !strings.Contains(got, "via alias PanelAlarm") || strings.Contains(got, "PanelStart (") {
		t.Errorf("member Alarm:\n%s", got)
	}
	got = tagUsesText(f, "nowhere.jsonl", "ShortStart", "", "", false)
	if !strings.Contains(got, "ShortStart is an alias of PanelStart: 1 uses of the target") {
		t.Errorf("an alias points to its target:\n%s", got)
	}
}

// writes_only leaves the reads out of tag_uses.
func TestLogixMCPWritesOnly(t *testing.T) {
	f, err := l5x.Parse([]byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="M" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="M">
<Tags><Tag Name="Run" TagType="Base" DataType="BOOL"/></Tags>
<Programs><Program Name="P" MainRoutineName="Main"><Routines>
<Routine Name="Main" Type="RLL"><RLLContent>
<Rung Number="0" Type="N"><Text><![CDATA[XIC(Run)OTE(Lamp);]]></Text></Rung>
<Rung Number="1" Type="N"><Text><![CDATA[XIC(Go)OTL(Run);]]></Text></Rung>
</RLLContent></Routine>
</Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`))
	if err != nil {
		t.Fatal(err)
	}
	all := tagUsesText(f, "nowhere.jsonl", "Run", "", "", false)
	only := tagUsesText(f, "nowhere.jsonl", "Run", "", "", true)
	if !strings.Contains(all, "rung 0 [read]") || !strings.Contains(all, "rung 1 [write]") {
		t.Errorf("all uses:\n%s", all)
	}
	if strings.Contains(only, "rung 0") || !strings.Contains(only, "rung 1 [write]") {
		t.Errorf("writes only:\n%s", only)
	}
}

const tinyL5X = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" TargetName="M" TargetType="Controller" ContainsContext="true">
<Controller Use="Target" Name="M">
<Tags><Tag Name="Level" TagType="Base" DataType="REAL" Radix="Float" Constant="false" ExternalAccess="Read/Write"/></Tags>
<Programs><Program Name="P" MainRoutineName="Main"><Routines>
<Routine Name="Main" Type="ST"><STContent><Line Number="0">Level := 1.0;</Line></STContent></Routine>
</Routines></Program></Programs>
</Controller>
</RSLogix5000Content>
`

// Streamable HTTP without sessions: one message per POST, JSON back, 202 for a notification, and nothing else
// allowed. Every tool says it only reads.
func TestLogixMCPHTTP(t *testing.T) {
	f, err := l5x.Parse([]byte(tinyL5X))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(mcpHTTPHandler(f, "nowhere.jsonl", newLiveSource("http://127.0.0.1:1")))
	defer server.Close()
	post := func(body string, headers map[string]string) (int, string) {
		req, _ := http.NewRequest(http.MethodPost, server.URL, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		return resp.StatusCode, b.String()
	}

	status, body := post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`, nil)
	if status != http.StatusOK || !strings.Contains(body, `"naut-logix"`) {
		t.Fatalf("initialize = %d %s", status, body)
	}
	if status, body = post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, nil); status != http.StatusAccepted || body != "" {
		t.Fatalf("notification = %d %q; want 202 and no body", status, body)
	}

	status, body = post(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, nil)
	var listed struct {
		Result struct {
			Tools []struct {
				Name        string
				Annotations map[string]any
			}
		}
	}
	if err := json.Unmarshal([]byte(body), &listed); err != nil || status != http.StatusOK || len(listed.Result.Tools) != len(mcpTools) {
		t.Fatalf("tools/list = %d %s (%v)", status, body, err)
	}
	for _, tool := range listed.Result.Tools {
		if tool.Annotations["readOnlyHint"] != true {
			t.Errorf("tool %s does not announce readOnlyHint=true: %v", tool.Name, tool.Annotations)
		}
	}

	status, body = post(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"project","arguments":{}}}`, nil)
	if status != http.StatusOK || !strings.Contains(body, "Program:P") {
		t.Fatalf("tools/call project = %d %s", status, body)
	}
	if status, body = post(`{not json`, nil); status != http.StatusOK || !strings.Contains(body, "-32700") {
		t.Fatalf("a malformed message = %d %s; want a JSON-RPC parse error", status, body)
	}

	if status, _ = post(`{"jsonrpc":"2.0","id":4,"method":"ping"}`, map[string]string{"Origin": "https://evil.example"}); status != http.StatusForbidden {
		t.Fatalf("a foreign origin = %d; want 403", status)
	}
	if status, _ = post(`{"jsonrpc":"2.0","id":5,"method":"ping"}`, map[string]string{"Origin": "http://localhost:3000"}); status != http.StatusOK {
		t.Fatalf("a local origin = %d; want 200", status)
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		req, _ := http.NewRequest(method, server.URL, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s = %d; want 405", method, resp.StatusCode)
		}
	}
}
