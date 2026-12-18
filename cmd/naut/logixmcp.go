package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/joyautomation/nautilus/lang/l5x"
)

// `naut logix mcp <file.L5X>` serves an export to an agent over the Model
// Context Protocol on stdio (or Streamable HTTP on the loopback with --http),
// so it can read a Logix project the way it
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
	{"overview", "Start here after project: how the tasks schedule the programs and, for one program, its routines as the main routine calls them with a line saying what each is, and what it exchanges with the outside (tags only read, tags only written, exchange structures with who writes and reads them).", mcpSchema(nil, "program", "a program's name, as listed by project; omit for the programs of the controller")},
	{"summary", "What one routine does without reading it: what calls it and what it calls, the tags it writes (and who else reads them), reads (and who writes them), and both. Use it to choose what to read next.", mcpSchema([]string{"ref"}, "ref", "the routine, e.g. \"Program:Main/MainRoutine\" as listed by project")},
	{"routine", "Routines as text: ladder rungs (with comments), structured text, or an SFC's steps, transitions and actions.", mcpSchema([]string{"ref"}, "ref", "the routine, e.g. \"Program:Main/MainRoutine\" as listed by project; several separated by commas")},
	{"search_tags", "Find tags by part of their name or description.", mcpSchema([]string{"query"}, "query", "text to look for, case ignored")},
	{"tag_uses", "Where a tag is used, each use marked read or write: ladder rungs, ST lines, SFC steps, transitions and actions, FBD elements. With member, only that member (uses of the whole tag, which reach it, are listed too). With scope \"AOI:<name>\", a parameter or local tag inside that Add-On Instruction.", mcpSchema([]string{"tag"}, "tag", "the tag's name", "scope", "\"Program:<name>\" for a program's own tag; \"AOI:<name>\" for a parameter or local tag of an Add-On Instruction; omit for a controller tag (or a program tag whose name is unique)", "member", "one member of the tag, e.g. \"really_done\", \"Result.fit_ok\" or \"[6].PRE\"", "writes_only", "\"true\" for the uses that write the tag, or may (an instruction whose direction is not known), leaving the reads out")},
	{"aoi", "An Add-On Instruction: its parameters (those listed in each call are starred), local tags, routines and instances, and every call with the tag bound to each parameter. Use it to link a parameter seen inside the logic to the controller tag behind it.", mcpSchema([]string{"name"}, "name", "the Add-On Instruction's name, as listed by project")},
	{"tag", "One tag: type, description, member comments, data type members and the value saved in the export (timer and step presets included; not live).", mcpSchema([]string{"tag"}, "tag", "the tag's name", "scope", "\"Program:<name>\" for a program's own tag", "member", "part of the value, e.g. \"[6].PRE\"")},
	{"search_code", "Find text in the code and rung comments, e.g. \"service_request := 9\" or \"MOV(35\".", mcpSchema([]string{"query"}, "query", "text to look for, case ignored")},
	{"trace", "Follow a tag's value over several steps: what is computed from it (down) or what it is computed from (up). Works on whole tags.", mcpSchema([]string{"tag"}, "tag", "the tag's name", "scope", "\"Program:<name>\" for a program's own tag; omit for a controller tag", "direction", "\"down\" (default) or \"up\"", "depth", "steps to follow, 1 to 5, default 2")},
	{"history", "What changed while `naut logix record` was running: a period, the moments around a time, or with no argument an overview.", mcpSchema(nil, "from", "start, \"10:02\", \"10:02:14.5\" or RFC 3339", "to", "end of the period", "at", "instead of from/to: a moment to look around", "seconds", "half width around at, default 5", "tag", "only these: parts of names or globs, comma-separated")},
	{"values", "Current values read from the running controller (`naut logix serve`): names or globs, comma separated, e.g. \"R062_Exch_PC_PLC.service_request\" for a member, \"R062_Exch_PC_PLC\" for a whole structure or \"*Take_Photo*.X\". Needs a controller at --source.", mcpSchema([]string{"tags"}, "tags", "tag names, members or globs, comma separated; a program tag is found without its program prefix")},
	{"sfc", "An SFC routine as a state machine: for each step what it runs, what enters and leaves it and under which condition. With a controller reachable, the active steps and for how long, and for each transition that does not fire what holds its condition.", mcpSchema([]string{"ref"}, "ref", "the SFC routine, e.g. \"Program:Main/Sequence\" as listed by project")},
	{"calls", "Which routines call which with JSR; with ref, only that routine's callers and callees.", mcpSchema(nil, "ref", "optional routine, as listed by project")},
}

// tagUsesText answers tag_uses. Without a scope a name that is only a
// program's own tag is searched in each program that has it, and a name that
// is no tag at all says what it is.
func tagUsesText(f *l5x.File, journal, tag, scope, member string, writesOnly bool) string {
	scopes := []string{scope}
	if scope == "" {
		if ps := programsWithTag(f, tag); len(ps) > 0 && !hasControllerTag(f, tag) {
			scopes = scopes[:0]
			for _, p := range ps {
				scopes = append(scopes, "Program:"+p)
			}
		}
	}
	var b strings.Builder
	total := 0
	writes := false
	for _, sc := range scopes {
		r := l5x.TagReferencesMember(f, tag, sc, member)
		total += len(r.Uses)
		for _, u := range r.Uses {
			// A write is certain when the member itself is written; the whole
			// tag passed to an instruction only may be.
			writes = writes || u.Via == "" && (strings.Contains(u.Access, "write") || u.Access == "?")
		}
		if len(scopes) > 1 {
			fmt.Fprintf(&b, "%s: ", sc)
		}
		fmt.Fprintf(&b, "%d uses", len(r.Uses))
		if r.Truncated {
			b.WriteString(", list cut short")
		}
		b.WriteString("\n")
		for _, u := range r.Uses {
			if writesOnly && !u.ChangesTag() {
				continue
			}
			via := ""
			if u.Via != "" {
				via = " (" + u.Via + ")"
			}
			fmt.Fprintf(&b, "%s %s [%s]%s: %s\n", u.Ref, u.Where, u.Access, via, u.Full)
		}
		// What an alias of the tag (or of its member) stands for is used where
		// the alias is; and an alias is used where its target is.
		var idle []string
		for _, h := range l5x.AliasUses(f, tag, sc, member) {
			if len(h.Refs.Uses) == 0 {
				idle = append(idle, h.Alias)
				continue
			}
			total += len(h.Refs.Uses)
			fmt.Fprintf(&b, "via alias %s (-> %s): %d uses\n", h.Alias, h.Target, len(h.Refs.Uses))
			for _, u := range h.Refs.Uses {
				writes = writes || strings.Contains(u.Access, "write") || u.Access == "?"
				if writesOnly && !u.ChangesTag() {
					continue
				}
				fmt.Fprintf(&b, "%s %s [%s] (alias %s): %s\n", u.Ref, u.Where, u.Access, h.Alias, u.Full)
			}
		}
		if len(idle) > 0 {
			fmt.Fprintf(&b, "aliases never used: %s\n", strings.Join(idle, ", "))
		}
		if base, tscope, path, ok := l5x.AliasTarget(f, tag, sc); ok {
			t := l5x.TagReferencesMember(f, base, tscope, path)
			total += len(t.Uses)
			fmt.Fprintf(&b, "%s is an alias of %s%s: %d uses of the target\n", tag, base, path, len(t.Uses))
			for _, u := range t.Uses {
				writes = writes || u.Via == "" && (strings.Contains(u.Access, "write") || u.Access == "?")
				if writesOnly && !u.ChangesTag() {
					continue
				}
				fmt.Fprintf(&b, "%s %s [%s] (target %s): %s\n", u.Ref, u.Where, u.Access, base, u.Full)
			}
		}
	}
	if total == 0 {
		h := ""
		if aoi, ok := strings.CutPrefix(scope, "AOI:"); ok {
			h = l5x.AOIScopeHint(f, aoi, tag)
		} else {
			h = l5x.UnknownTagHint(f, tag)
		}
		if h != "" {
			b.WriteString(h + "\n")
		}
	}
	if !writes {
		b.WriteString(externalWriteNote(f, journal, tag, member))
	}
	return b.String()
}

// externalWriteNote says when the journal saw the tag change while the code
// has no write to it: something outside the logic writes it (the PC over
// EtherNet/IP, an HMI, a module, or an instruction whose body is not in the
// export).
func externalWriteNote(f *l5x.File, journal, tag, member string) string {
	file, err := os.Open(journal)
	if err != nil {
		return ""
	}
	defer file.Close()
	prefixes := []string{strings.ToLower(tag)}
	for _, p := range f.Controller.Programs {
		prefixes = append(prefixes, strings.ToLower(p.Name+"_"+tag))
	}
	member = strings.TrimPrefix(strings.TrimSpace(member), ".")
	count := map[string]int{}
	var first, last string
	sc := bufio.NewScanner(file)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var e struct {
			T    string   `json:"t"`
			Tag  string   `json:"tag"`
			From *float64 `json:"from"`
		}
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.Tag == "" || e.From == nil {
			continue
		}
		leaf := strings.ToLower(e.Tag)
		for _, p := range prefixes {
			rest, ok := strings.CutPrefix(leaf, p)
			if !ok || (rest != "" && rest[0] != '.' && rest[0] != '[') {
				continue
			}
			if member != "" && !strings.HasPrefix(strings.TrimPrefix(rest, "."), strings.ToLower(member)) && !strings.HasPrefix(rest, strings.ToLower(member)) {
				continue
			}
			count[e.Tag]++
			if first == "" || e.T < first {
				first = e.T
			}
			if e.T > last {
				last = e.T
			}
			break
		}
	}
	if len(count) == 0 {
		return ""
	}
	type kv struct {
		n string
		c int
	}
	var all []kv
	total := 0
	for n, c := range count {
		all = append(all, kv{n, c})
		total += c
	}
	sort.Slice(all, func(i, j int) bool { return all[i].c > all[j].c || all[i].c == all[j].c && all[i].n < all[j].n })
	var top []string
	for i, x := range all {
		if i == 5 {
			break
		}
		top = append(top, fmt.Sprintf("%s (%d)", x.n, x.c))
	}
	return fmt.Sprintf("no direct write in the code, yet the journal saw it change %d times (%s to %s): %s. Something outside writes it: the PC, an HMI, a module, or an instruction whose body is not in the export.\n",
		total, clock(first), clock(last), strings.Join(top, ", "))
}

// clock is the time of day of an RFC 3339 stamp.
func clock(t string) string {
	if len(t) >= 19 {
		return t[11:19]
	}
	return t
}

func hasControllerTag(f *l5x.File, name string) bool {
	for _, t := range f.Controller.Tags {
		if strings.EqualFold(t.Name, name) {
			return true
		}
	}
	return false
}

// programsWithTag lists the programs that declare a tag of that name.
func programsWithTag(f *l5x.File, name string) []string {
	var out []string
	for _, p := range f.Controller.Programs {
		for _, t := range p.Tags {
			if strings.EqualFold(t.Name, name) {
				out = append(out, p.Name)
				break
			}
		}
	}
	return out
}

// callsText lists the calls: with ref, one routine's callers and callees as
// "from -> to"; without, one line per caller listing its callees, the
// program of a routine given once.
func callsText(calls []l5x.Call, ref string) string {
	if ref != "" {
		var out []string
		for _, c := range calls {
			if strings.EqualFold(c.From, ref) || strings.EqualFold(c.To, ref) {
				out = append(out, c.From+" -> "+c.To)
			}
		}
		sort.Strings(out)
		if len(out) == 0 {
			return "no JSR call found"
		}
		return strings.Join(out, "\n")
	}
	if len(calls) == 0 {
		return "no JSR call found"
	}
	var order []string
	by := map[string][]string{}
	for _, c := range calls {
		if _, ok := by[c.From]; !ok {
			order = append(order, c.From)
		}
		scope, _, _ := strings.Cut(c.From, "/")
		by[c.From] = append(by[c.From], strings.TrimPrefix(c.To, scope+"/"))
	}
	var b strings.Builder
	b.WriteString("caller -> callees (same program unless written in full)\n")
	for _, from := range order {
		fmt.Fprintf(&b, "%s -> %s\n", from, strings.Join(by[from], ", "))
	}
	return b.String()
}

func mcpCall(f *l5x.File, journal string, live *liveSource, name string, args map[string]string) (string, error) {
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
	case "values":
		if args["tags"] == "" {
			return "", fmt.Errorf("tags is required")
		}
		st, err := live.read()
		if err != nil {
			return "", err
		}
		return liveValuesText(f, st, args["tags"]), nil
	case "sfc":
		var lookup l5x.Lookup
		note := ""
		if st, err := live.read(); err == nil {
			lookup = st.lookup
		} else {
			note = "(" + err.Error() + ")\n"
		}
		text, err := l5x.SFCText(f, args["ref"], lookup)
		return note + text, err
	case "summary":
		return l5x.DigestText(f, args["ref"])
	case "overview":
		return l5x.OverviewText(f, args["program"])
	case "aoi":
		return l5x.AOIText(f, args["name"])
	case "tag_uses":
		if args["tag"] == "" {
			return "", fmt.Errorf("tag is required")
		}
		return tagUsesText(f, journal, args["tag"], args["scope"], args["member"], strings.EqualFold(args["writes_only"], "true")), nil
	case "calls":
		return callsText(l5x.Calls(f), args["ref"]), nil
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

// mcpListedTool is a tool as tools/list shows it. Every tool here only reads, and says so: a client that
// separates reading from writing relies on it.
type mcpListedTool struct {
	mcpTool
	Annotations map[string]any `json:"annotations"`
}

func listedMCPTools() []mcpListedTool {
	listed := make([]mcpListedTool, len(mcpTools))
	for i, tool := range mcpTools {
		listed[i] = mcpListedTool{mcpTool: tool, Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false}}
	}
	return listed
}

// answerMCP answers one JSON-RPC message. It returns nil for a notification, which wants no answer.
func answerMCP(raw []byte, f *l5x.File, journal string, live *liveSource) map[string]any {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			ProtocolVersion string         `json:"protocolVersion"`
			Name            string         `json:"name"`
			Arguments       map[string]any `json:"arguments"`
		} `json:"params"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": err.Error()}}
	}
	if len(req.ID) == 0 {
		return nil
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
		resp["result"] = map[string]any{"tools": listedMCPTools()}
	case "tools/call":
		// An agent may send a number where a string is declared.
		args := map[string]string{}
		for k, v := range req.Params.Arguments {
			args[k] = fmt.Sprint(v)
		}
		text, err := mcpCall(f, journal, live, req.Params.Name, args)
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
	return resp
}

// serveMCP answers newline-delimited JSON-RPC messages until in ends.
func serveMCP(in io.Reader, out io.Writer, f *l5x.File, journal string, live *liveSource) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		if resp := answerMCP(sc.Bytes(), f, journal, live); resp != nil {
			if err := enc.Encode(resp); err != nil {
				return err
			}
		}
	}
	return sc.Err()
}

// mcpHTTPHandler serves MCP as Streamable HTTP without sessions: one JSON-RPC message per POST, answered as JSON,
// and 202 for a notification. There is no stream from the server, so GET and DELETE are refused. A request that
// names an origin other than the machine itself is refused, so that a web page cannot drive the server.
func mcpHTTPHandler(f *l5x.File, journal string, live *liveSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") {
				http.Error(w, "origin not allowed", http.StatusForbidden)
				return
			}
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4*1024*1024))
		if err != nil {
			http.Error(w, "message too large or unreadable", http.StatusRequestEntityTooLarge)
			return
		}
		resp := answerMCP(raw, f, journal, live)
		if resp == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
}

// serveMCPHTTP serves the MCP on 127.0.0.1:port at /mcp until it fails.
func serveMCPHTTP(port int, f *l5x.File, journal string, live *liveSource) error {
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpHTTPHandler(f, journal, live))
	srv := &http.Server{Addr: net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	return srv.ListenAndServe()
}

func runLogixMCP(args []string) int {
	fs := flag.NewFlagSet("logix mcp", flag.ContinueOnError)
	source := fs.String("source", "http://localhost:8080", "controller base URL for the values and sfc tools (`naut logix serve`)")
	httpPort := fs.Int("http", 0, "serve Streamable HTTP on 127.0.0.1:`port` (path /mcp, no sessions) instead of stdio")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: naut logix mcp [--source URL] [--http PORT] <file.L5X> [changes.jsonl]")
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rest := fs.Args()
	if len(rest) < 1 || len(rest) > 2 {
		fs.Usage()
		return 2
	}
	f, err := l5x.ParseFile(rest[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "naut logix mcp:", err)
		return 1
	}
	// The journal `naut logix record` writes, by default beside the export.
	journal := filepath.Join(filepath.Dir(rest[0]), "changes.jsonl")
	if len(rest) == 2 {
		journal = rest[1]
	}
	live := newLiveSource(*source)
	var serveErr error
	if *httpPort > 0 {
		serveErr = serveMCPHTTP(*httpPort, f, journal, live)
	} else {
		serveErr = serveMCP(os.Stdin, os.Stdout, f, journal, live)
	}
	if serveErr != nil {
		fmt.Fprintln(os.Stderr, "naut logix mcp:", serveErr)
		return 1
	}
	return 0
}
