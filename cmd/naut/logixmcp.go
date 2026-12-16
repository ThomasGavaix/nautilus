package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/joyautomation/nautilus/lang/l5x"
)

// `naut logix mcp <file.L5X>` serves an export to an agent over the Model
// Context Protocol on stdio, so it can read a Logix project the way it
// reads a source tree. Read-only: it reads the file and never talks to a
// controller.

const mcpMaxText = 60000

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func mcpSchema(required []string, props ...string) map[string]any {
	p := map[string]any{}
	for i := 0; i+1 < len(props); i += 2 {
		p[props[i]] = map[string]any{"type": "string", "description": props[i+1]}
	}
	s := map[string]any{"type": "object", "properties": p}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

var mcpTools = []mcpTool{
	{"project", "The controller's structure: tasks, programs, every routine with its language, Add-On Instructions and I/O modules. Start here.", mcpSchema(nil)},
	{"routine", "Routines as text: ladder rungs (with comments), structured text, or an SFC's steps, transitions and actions.", mcpSchema([]string{"ref"}, "ref", "the routine, e.g. \"Program:Main/MainRoutine\" as listed by project; several separated by commas")},
	{"search_tags", "Find tags by part of their name or description.", mcpSchema([]string{"query"}, "query", "text to look for, case ignored")},
	{"tag_uses", "Where a tag is used, each use marked read or write: ladder rungs, ST lines, SFC steps, transitions and actions, FBD elements.", mcpSchema([]string{"tag"}, "tag", "the tag's name", "scope", "\"Program:<name>\" for a program's own tag; omit for a controller tag")},
	{"tag", "One tag: type, description, member comments, data type members and the value saved in the export (timer and step presets included; not live).", mcpSchema([]string{"tag"}, "tag", "the tag's name", "scope", "\"Program:<name>\" for a program's own tag", "member", "part of the value, e.g. \"[6].PRE\"")},
	{"search_code", "Find text in the code and rung comments, e.g. \"service_request := 9\" or \"MOV(35\".", mcpSchema([]string{"query"}, "query", "text to look for, case ignored")},
	{"trace", "Follow a tag's value over several steps: what is computed from it (down) or what it is computed from (up). Works on whole tags.", mcpSchema([]string{"tag"}, "tag", "the tag's name", "scope", "\"Program:<name>\" for a program's own tag; omit for a controller tag", "direction", "\"down\" (default) or \"up\"", "depth", "steps to follow, 1 to 5, default 2")},
	{"history", "What changed while `naut logix record` was running: a period, the moments around a time, or with no argument an overview.", mcpSchema(nil, "from", "start, \"10:02\", \"10:02:14.5\" or RFC 3339", "to", "end of the period", "at", "instead of from/to: a moment to look around", "seconds", "half width around at, default 5", "tag", "only these: parts of names or globs, comma-separated")},
	{"calls", "Which routines call which with JSR; with ref, only that routine's callers and callees.", mcpSchema(nil, "ref", "optional routine, as listed by project")},
}

func mcpCall(f *l5x.File, journal, name string, args map[string]string) (string, error) {
	switch name {
	case "history":
		file, err := os.Open(journal)
		if err != nil {
			return "", fmt.Errorf("no change journal at %s: run `naut logix record --out %s`", journal, journal)
		}
		defer file.Close()
		return historyText(file, historyQuery{From: args["from"], To: args["to"], At: args["at"], Seconds: args["seconds"], Tag: args["tag"]})
	case "project":
		return l5x.ProjectText(f), nil
	case "routine":
		var texts []string
		for _, ref := range strings.Split(args["ref"], ",") {
			text, err := l5x.RoutineText(f, strings.TrimSpace(ref))
			if err != nil {
				return "", err
			}
			texts = append(texts, text)
		}
		return strings.Join(texts, "\n\n"), nil
	case "tag":
		return l5x.TagText(f, args["tag"], args["scope"], args["member"])
	case "search_code":
		hits, total := l5x.SearchCode(f, args["query"], 100)
		var b strings.Builder
		fmt.Fprintf(&b, "%d places match, %d shown\n", total, len(hits))
		for _, h := range hits {
			fmt.Fprintf(&b, "%s %s: %s\n", h.Ref, h.Where, h.Text)
		}
		return b.String(), nil
	case "trace":
		depth := 2
		if d, err := strconv.Atoi(args["depth"]); err == nil {
			depth = min(max(d, 1), 5)
		}
		return l5x.TraceText(f, args["tag"], args["scope"], strings.EqualFold(args["direction"], "up"), depth)
	case "search_tags":
		hits, total := l5x.SearchTags(f, args["query"], 100)
		var b strings.Builder
		fmt.Fprintf(&b, "%d tags match, %d shown\n", total, len(hits))
		for _, h := range hits {
			scope := h.Scope
			if scope == "" {
				scope = "controller"
			}
			kind := h.DataType
			if h.Dims != "" {
				kind += "[" + h.Dims + "]"
			}
			if h.AliasFor != "" {
				kind = "alias of " + h.AliasFor
			}
			fmt.Fprintf(&b, "%s : %s (%s) %s\n", h.Name, kind, scope, h.Description)
		}
		return b.String(), nil
	case "tag_uses":
		if args["tag"] == "" {
			return "", fmt.Errorf("tag is required")
		}
		r := l5x.TagReferences(f, args["tag"], args["scope"])
		var b strings.Builder
		fmt.Fprintf(&b, "%d uses", len(r.Uses))
		if r.Truncated {
			b.WriteString(", list cut short")
		}
		b.WriteString("\n")
		for _, u := range r.Uses {
			fmt.Fprintf(&b, "%s %s [%s]: %s\n", u.Ref, u.Where, u.Access, u.Full)
		}
		return b.String(), nil
	case "calls":
		ref := args["ref"]
		var out []string
		for _, c := range l5x.Calls(f) {
			if ref == "" || strings.EqualFold(c.From, ref) || strings.EqualFold(c.To, ref) {
				out = append(out, c.From+" -> "+c.To)
			}
		}
		sort.Strings(out)
		if len(out) == 0 {
			return "no JSR call found", nil
		}
		return strings.Join(out, "\n"), nil
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

// serveMCP answers newline-delimited JSON-RPC messages until in ends.
func serveMCP(in io.Reader, out io.Writer, f *l5x.File, journal string) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				ProtocolVersion string         `json:"protocolVersion"`
				Name            string         `json:"name"`
				Arguments       map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			if err := enc.Encode(map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": err.Error()}}); err != nil {
				return err
			}
			continue
		}
		if len(req.ID) == 0 {
			continue // a notification wants no answer
		}
		resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		switch req.Method {
		case "initialize":
			v := req.Params.ProtocolVersion
			if v == "" {
				v = "2025-06-18"
			}
			resp["result"] = map[string]any{
				"protocolVersion": v,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "naut-logix", "version": "1"},
			}
		case "ping":
			resp["result"] = map[string]any{}
		case "tools/list":
			resp["result"] = map[string]any{"tools": mcpTools}
		case "tools/call":
			// An agent may send a number where a string is declared.
			args := map[string]string{}
			for k, v := range req.Params.Arguments {
				args[k] = fmt.Sprint(v)
			}
			text, err := mcpCall(f, journal, req.Params.Name, args)
			if err != nil {
				text = err.Error()
			}
			if len(text) > mcpMaxText {
				text = strings.ToValidUTF8(text[:mcpMaxText], "") + "\n… cut short: ask for something narrower"
			}
			resp["result"] = map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": err != nil}
		default:
			resp["error"] = map[string]any{"code": -32601, "message": "method not found: " + req.Method}
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return sc.Err()
}

func runLogixMCP(args []string) int {
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintln(os.Stderr, "usage: naut logix mcp <file.L5X> [changes.jsonl]")
		return 2
	}
	f, err := l5x.ParseFile(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "naut logix mcp:", err)
		return 1
	}
	// The journal `naut logix record` writes, by default beside the export.
	journal := filepath.Join(filepath.Dir(args[0]), "changes.jsonl")
	if len(args) == 2 {
		journal = args[1]
	}
	if err := serveMCP(os.Stdin, os.Stdout, f, journal); err != nil {
		fmt.Fprintln(os.Stderr, "naut logix mcp:", err)
		return 1
	}
	return 0
}
