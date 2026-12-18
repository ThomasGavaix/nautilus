// The Logix view's decisions, free of any vscode import so they can be
// tested directly: the CLI arguments, the Controller Organizer tree built
// from `naut logix graph --list`, and which routines can be drawn yet.
//
// The tree is what a Logix programmer expects from Studio 5000: tasks, the
// programs each scans, their routines, and Add-On Instructions. Every
// routine is listed whatever its language — the bug this replaces is a
// view that drew the ladder routines only, so a program written in FBD
// looked like one NOP rung.

/** `naut logix graph --list` output (lang/l5x/outline.go). */
export interface Outline {
  controller: string;
  tasks: { name: string; type: string; rateMs?: number; programs: string[] }[];
  programs: { name: string; main?: string; disabled?: boolean; routines: OutlineRoutine[]; tags?: OutlineTag[] }[];
  aois: { name: string; revision?: string; routines: OutlineRoutine[]; instances: AOIInstance[] }[];
  // Absent from a naut that predates them: the tree then has no such folders.
  tags?: OutlineTag[];
  dataTypes?: { name: string; user: boolean; description?: string; members: { name: string; dataType: string; dim?: number }[] }[];
  modules?: OutlineModule[];
}

export interface OutlineTag {
  name: string;
  dataType?: string;
  dims?: string;
  aliasFor?: string;
  description?: string;
  comments?: Record<string, string>; // by operand: ".DN", "[3]"
}

export interface OutlineModule {
  name: string;
  catalog?: string;
  parent?: string; // absent for the root (the controller's Local module)
  address?: string;
  inhibited?: boolean;
}

/** What a routine's elements are called, by lower-cased operand: tag
 * descriptions and member comments, a program's own tag over a controller
 * tag of the same name. */
export function descriptionMap(o: Outline, ref: string): Record<string, string> {
  const program = /^Program:([^/]+)\//.exec(ref)?.[1];
  const byName = new Map<string, OutlineTag>();
  for (const t of o.tags ?? []) byName.set(t.name.toLowerCase(), t);
  for (const t of o.programs.find((p) => p.name === program)?.tags ?? []) byName.set(t.name.toLowerCase(), t);
  const out: Record<string, string> = {};
  for (const [name, t] of byName) {
    if (t.description) out[name] = t.description.replace(/\s+/g, " ").trim();
    for (const [operand, text] of Object.entries(t.comments ?? {})) out[name + operand.toLowerCase()] = text.replace(/\s+/g, " ").trim();
  }
  return out;
}

export interface OutlineRoutine {
  name: string;
  type: string; // RLL | ST | FBD | SFC
  ref: string; // "Program:<p>/<r>" or "AOI:<a>/<r>": selects it for `naut logix graph`
  line: number;
}

export interface AOIInstance {
  tag: string;
  scope?: string;
  dims?: string;
}

/** The outline of the export on stdin. */
export function outlineArgs(): string[] {
  return ["logix", "graph", "--list", "-"];
}

/** One routine of the export on stdin, AOI routines included. Flags go
 * before the positional arguments: Go's flag package stops at the first
 * positional, so `- ref -aois` would read -aois as a third argument. */
export function routineArgs(ref: string): string[] {
  return ["logix", "graph", "-aois", "-", ref];
}

/** A failed `naut logix graph` call, worded for a person. A naut from
 * before --list (0.23 and older) rejects the flag: say to update rather
 * than show Go's flag error. */
export function graphFailure(stderr: string, fallback: string): string {
  if (/flag provided but not defined: -(-)?(list|aois)/.test(stderr)) {
    return "the Logix view needs a newer naut (after 0.23) — run nautilus: Install or Update the naut CLI";
  }
  const line = stderr.trim().split("\n").pop();
  return line ? line : fallback;
}

/** Which view shows a routine: the ladder view for RLL, the FBD preview
 * for FBD, a read-only text document for ST (`naut logix graph` emits
 * each), the SFC view for SFC. undefined for a language not shown yet,
 * which is listed and says so instead of disappearing. */
export function viewOf(type: string): "ld" | "fbd" | "st" | "sfc" | undefined {
  switch (type.toUpperCase()) {
    case "RLL":
      return "ld";
    case "FBD":
      return "fbd";
    case "ST":
      return "st";
    case "SFC":
      return "sfc";
  }
  return undefined;
}

/** Can this routine be drawn yet? */
export function drawable(type: string): boolean {
  return viewOf(type) !== undefined;
}

/** The message that hands a routine's model to the diagram webview, and
 * what it drew (rungs of a ladder, elements of an FBD sheet set). */
export function modelMessage(
  type: string,
  model: unknown,
  title: string
): { message: Record<string, unknown>; drawn: { rungs?: number; elements?: number } } {
  if (viewOf(type) === "fbd") {
    const nodes = (model as { nodes?: unknown[] }).nodes;
    return {
      message: { type: "model", model, title, readOnly: true },
      drawn: { elements: Array.isArray(nodes) ? nodes.length : 0 },
    };
  }
  if (viewOf(type) === "sfc") {
    const steps = (model as { steps?: unknown[] }).steps;
    return {
      message: { type: "sfcModel", model, title, readOnly: true },
      drawn: { elements: Array.isArray(steps) ? steps.length : 0 },
    };
  }
  const rungs = (model as { rungs?: unknown[] }).rungs;
  return {
    message: { type: "ldModel", model, title, readOnly: true },
    drawn: { rungs: Array.isArray(rungs) ? rungs.length : 0 },
  };
}

const LANGUAGE_NAMES: Record<string, string> = {
  RLL: "Ladder",
  FBD: "Function Block",
  ST: "Structured Text",
  SFC: "Sequential Function Chart",
};

export function languageName(type: string): string {
  return LANGUAGE_NAMES[type.toUpperCase()] ?? type;
}

/** What opening a routine that cannot be drawn yet says. */
export function notDrawnMessage(r: OutlineRoutine): string {
  return `nautilus: ${routineTitle(r)} is ${languageName(r.type)} (${r.type}), which the Logix view does not draw yet — it can show you the routine in the L5X instead.`;
}

export type TreeNode =
  | { kind: "folder"; label: string; children: TreeNode[] }
  | { kind: "task"; label: string; description: string; children: TreeNode[] }
  | { kind: "program"; label: string; description?: string; children: TreeNode[] }
  | { kind: "aoi"; label: string; description?: string; children: TreeNode[] }
  | { kind: "routine"; label: string; description: string; routine: OutlineRoutine; main: boolean }
  // A tag, data type, member or I/O module: shown, not opened.
  | { kind: "node"; label: string; description?: string; tooltip?: string; icon: string; children: TreeNode[] };

function taskDescription(t: Outline["tasks"][number]): string {
  const kind = t.type ? t.type.charAt(0) + t.type.slice(1).toLowerCase() : "";
  return t.rateMs ? `${kind}, ${t.rateMs} ms` : kind;
}

function routineNode(r: OutlineRoutine, main: boolean): TreeNode {
  const parts = [r.type];
  if (main) parts.push("main");
  if (!drawable(r.type)) parts.push("not drawn yet");
  return { kind: "routine", label: r.name, description: parts.join(" · "), routine: r, main };
}

/** "DINT", "REAL[4]", "BOOL[2 3]" — a type with its array dimensions. */
function typeText(dataType: string | undefined, dims: string | undefined): string {
  const t = dataType ?? "";
  return dims ? `${t}[${dims.trim().split(/\s+/).join(",")}]` : t;
}

function tagNode(t: OutlineTag): TreeNode {
  const alias = t.aliasFor ? `alias of ${t.aliasFor}` : typeText(t.dataType, t.dims);
  return {
    kind: "node",
    label: t.name,
    description: t.description ? `${alias} · ${t.description}` : alias,
    tooltip: t.description ? `${t.name} — ${alias}\n${t.description}` : `${t.name} — ${alias}`,
    icon: t.aliasFor ? "symbol-reference" : "symbol-variable",
    children: [],
  };
}

function tagsFolder(label: string, tags: OutlineTag[] | undefined): TreeNode[] {
  if (!tags?.length) return [];
  return [{ kind: "node", label, description: String(tags.length), icon: "symbol-variable", children: tags.map(tagNode) }];
}

function programNode(p: Outline["programs"][number]): TreeNode {
  // The main routine first, as Studio lists it; the rest in export order.
  const rs = [...p.routines].sort((a, b) => Number(b.name === p.main) - Number(a.name === p.main));
  return {
    kind: "program",
    label: p.name,
    description: p.disabled ? "disabled" : undefined,
    children: [...tagsFolder("Program Tags", p.tags), ...rs.map((r) => routineNode(r, r.name === p.main))],
  };
}

function dataTypeFolders(o: Outline): TreeNode[] {
  const out: TreeNode[] = [];
  for (const [label, user] of [["User-Defined", true], ["Module-Defined", false]] as const) {
    const ts = (o.dataTypes ?? []).filter((d) => d.user === user);
    if (!ts.length) continue;
    out.push({
      kind: "node",
      label,
      description: String(ts.length),
      icon: "symbol-struct",
      children: ts.map((d) => ({
        kind: "node",
        label: d.name,
        description: d.description,
        tooltip: d.description ? `${d.name}\n${d.description}` : d.name,
        icon: "symbol-struct",
        children: d.members.map((m) => ({
          kind: "node",
          label: m.name,
          description: typeText(m.dataType, m.dim ? String(m.dim) : undefined),
          icon: "symbol-field",
          children: [],
        })),
      })),
    });
  }
  return out;
}

/** The I/O configuration as Studio shows it: modules under the module
 * they hang off, the controller's Local module at the root. A module
 * whose parent is not in the export is a root too, rather than lost. */
function moduleTree(modules: OutlineModule[] | undefined): TreeNode[] {
  if (!modules?.length) return [];
  const known = new Set(modules.map((m) => m.name.toLowerCase()));
  const kids = new Map<string, OutlineModule[]>();
  const roots: OutlineModule[] = [];
  for (const m of modules) {
    const parent = m.parent?.toLowerCase();
    if (parent && known.has(parent)) kids.set(parent, [...(kids.get(parent) ?? []), m]);
    else roots.push(m);
  }
  const node = (m: OutlineModule): TreeNode => {
    const bits = [m.catalog, m.address, m.inhibited ? "inhibited" : undefined].filter(Boolean);
    return {
      kind: "node",
      label: m.name,
      description: bits.join(" · "),
      tooltip: `${m.name}${bits.length ? " — " + bits.join(" · ") : ""}`,
      icon: m.inhibited ? "circle-slash" : "chip",
      children: (kids.get(m.name.toLowerCase()) ?? []).map(node),
    };
  };
  return roots.map(node);
}

/** The Controller Organizer: tasks and the programs they scan (in scan
 * order), programs no task scans, then Add-On Instructions. A program
 * scheduled in two tasks appears under both, as in Studio. Names compare
 * case-insensitively, as Logix compares them. */
export function buildTree(o: Outline): TreeNode[] {
  const byName = new Map(o.programs.map((p) => [p.name.toLowerCase(), p]));
  const scheduled = new Set<string>();
  const out: TreeNode[] = [...tagsFolder("Controller Tags", o.tags)];
  if (o.tasks.length) {
    out.push({
      kind: "folder",
      label: "Tasks",
      children: o.tasks.map((t) => ({
        kind: "task",
        label: t.name,
        description: taskDescription(t),
        children: t.programs.flatMap((name) => {
          const p = byName.get(name.toLowerCase());
          if (!p) return [];
          scheduled.add(name.toLowerCase());
          return [programNode(p)];
        }),
      })),
    });
  }
  const unscheduled = o.programs.filter((p) => !scheduled.has(p.name.toLowerCase()));
  if (unscheduled.length) {
    out.push({ kind: "folder", label: "Unscheduled Programs", children: unscheduled.map(programNode) });
  }
  if (o.aois.length) {
    out.push({
      kind: "folder",
      label: "Add-On Instructions",
      children: o.aois.map((a) => ({
        kind: "aoi",
        label: a.name,
        description: a.revision ? `v${a.revision}` : undefined,
        children: a.routines.map((r) => routineNode(r, false)),
      })),
    });
  }
  const types = dataTypeFolders(o);
  if (types.length) out.push({ kind: "folder", label: "Data Types", children: types });
  const io = moduleTree(o.modules);
  if (io.length) out.push({ kind: "folder", label: "I/O Configuration", children: io });
  return out;
}

/** How a routine is named to a person: "MainProgram/Flow" for a
 * program's (Studio's own way of writing it), "AOI:Valve/Logic" for an
 * Add-On Instruction's, which could otherwise read as a program's. */
export function routineTitle(r: OutlineRoutine): string {
  return r.ref.replace(/^Program:/i, "");
}

/** Every routine, for the "Open Logix Routine…" picker: programs' first,
 * then AOIs', each labelled with its owner so two routines of the same
 * name in different programs stay distinguishable. */
export function routinePicks(o: Outline): { label: string; description: string; routine: OutlineRoutine }[] {
  const all = [...o.programs.flatMap((p) => p.routines), ...o.aois.flatMap((a) => a.routines)];
  return all.map((r) => ({
    label: routineTitle(r),
    description: drawable(r.type) ? r.type : `${r.type} · not drawn yet`,
    routine: r,
  }));
}

// ── AOI instance context ─────────────────────────────────────────────────
// An Add-On Instruction's logic names its own parameters and locals; what
// they hold depends on which instance is running it. Like a Logix IDE's
// "instance context", the view reads one instance: the model's AOI scope
// becomes "AOI:<name>@<instance as served>", which the webview resolves
// against that instance's members (liveResolve.ts resolveScoped).

/** The name the tag store serves a Logix tag under (eip.Ident, which
 * `naut logix serve` and `naut eip import` use): "Program:Main" + "Pump"
 * → "Main_Pump". Two tags whose names collide this way are told apart by
 * serve with a numeric suffix, which this cannot know. */
export function servedName(tag: string, scope?: string): string {
  let s = (scope ? scope + "." + tag : tag).replace(/^Program:/, "");
  s = s.replace(/[^A-Za-z0-9]/g, "_").replace(/^_+|_+$/g, "");
  s = s.replace(/_{2,}/g, "_");
  if (s === "" || /^[0-9]/.test(s)) s = "Tag_" + s;
  return s;
}

export interface InstanceChoice {
  /** How a person names it: "FlowScale", "MainProgram.TankScale", "Bank[2]". */
  label: string;
  /** How the tag store serves it: "FlowScale", "MainProgram_TankScale", "Bank[2]". */
  served: string;
}

/** The instances of an AOI the outline knows, an array's elements each
 * one (up to 64 of them: a picker of thousands helps nobody). */
export function instanceChoices(o: Outline | undefined, aoi: string): InstanceChoice[] {
  const a = o?.aois.find((x) => x.name.toLowerCase() === aoi.toLowerCase());
  if (!a) return [];
  const out: InstanceChoice[] = [];
  for (const inst of a.instances) {
    const label = inst.scope ? inst.scope.replace(/^Program:/, "") + "." + inst.tag : inst.tag;
    const served = servedName(inst.tag, inst.scope);
    const n = Number(inst.dims ?? "");
    if (Number.isInteger(n) && n > 0) {
      for (let i = 0; i < Math.min(n, 64); i++) out.push({ label: `${label}[${i}]`, served: `${served}[${i}]` });
    } else {
      out.push({ label, served });
    }
  }
  return out;
}

/** The AOI a routine belongs to ("AOI:Scaler/Logic" → "Scaler"), or
 * undefined for a program's routine. */
export function aoiOf(r: OutlineRoutine): string | undefined {
  const m = /^AOI:([^/]+)\//i.exec(r.ref);
  return m ? m[1] : undefined;
}

/** The model of an AOI routine read in an instance's context: every
 * "AOI:<aoi>" scope (a ladder's rungs, an FBD model's) becomes
 * "AOI:<aoi>@<served>". Unchanged without an instance, so the routine
 * shows no values rather than another instance's or a namesake tag's. */
export function inInstance(model: unknown, aoi: string, served: string | undefined): unknown {
  if (!served || model === null || typeof model !== "object") return model;
  const want = ("AOI:" + aoi).toLowerCase();
  const scoped = (s: unknown) => (typeof s === "string" && s.toLowerCase() === want ? `AOI:${aoi}@${served}` : s);
  const m = model as { scope?: unknown; rungs?: { scope?: unknown }[] };
  const out: Record<string, unknown> = { ...(model as Record<string, unknown>) };
  if (m.scope !== undefined) out.scope = scoped(m.scope);
  if (Array.isArray(m.rungs)) out.rungs = m.rungs.map((r) => ({ ...r, scope: scoped(r.scope) }));
  return out;
}

/** The instance an AOI's routine reads: the one picked, while the project
 * still has it (a pick renamed or removed in the L5X is dropped — reading
 * whatever now has its name would be another tag's values; it is kept
 * while the outline is unknown), else the only instance there is, else
 * none. */
export function resolveInstance(
  picked: InstanceChoice | undefined,
  o: Outline | undefined,
  aoi: string
): InstanceChoice | undefined {
  const choices = instanceChoices(o, aoi);
  if (picked && (!o || choices.some((c) => c.served === picked.served))) return picked;
  return choices.length === 1 ? choices[0] : undefined;
}

// ── tag search and where-used ────────────────────────────────────────────
// "Where is this tag used?" is the first question about a controller you
// did not write. The picker lists every tag the outline knows; the uses
// come from `naut logix graph --refs` (ladder, ST and SFC; FBD not yet).

export interface TagUse {
  ref: string; // the routine, as OutlineRoutine.ref
  kind: string; // rung | line | step | transition | action
  where: string; // "rung 19"
  text: string;
  line: number;
  routine: string; // "Program/Routine", for display
  access?: string; // read | write | read/write | ? | "" (a comment); absent from a naut that predates it
  via?: string; // "alias X" or "target X": the use is of another name for the tag
  name?: string; // what the code writes there when it is not the tag searched
}

/** What to mark in the diagram for a use: the name the code writes there. */
export function markedName(u: TagUse, tag: string): string {
  return u.name || tag;
}

/** The text of a use in a list: through which name, when not the tag's own. */
export function useText(u: TagUse): string {
  return u.via ? `(${u.via}) ${u.text}` : u.text;
}

export interface TagRefs {
  tag: string;
  scope?: string;
  uses: TagUse[];
  truncated?: boolean;
}

/** The uses of a tag. Flags before the positional, as for the others. */
export function refsArgs(tag: string, scope?: string): string[] {
  return ["logix", "graph", "--refs", tag, ...(scope ? ["--scope", scope] : []), "-"];
}

export interface TagPick {
  label: string;
  description: string;
  detail?: string;
  tag: string;
  scope?: string;
}

/** Every tag of the outline: controller tags, then each program's. The
 * description is what you search by (type and where it lives), the detail
 * the tag's own description. */
export function tagPicks(o: Outline): TagPick[] {
  const pick = (t: OutlineTag, scope?: string): TagPick => ({
    label: t.name,
    description: [t.aliasFor ? `alias of ${t.aliasFor}` : typeText(t.dataType, t.dims), scope ? scope.replace(/^Program:/, "") : "controller"].join(" · "),
    detail: t.description,
    tag: t.name,
    scope,
  });
  return [
    ...(o.tags ?? []).map((t) => pick(t)),
    ...o.programs.flatMap((p) => (p.tags ?? []).map((t) => pick(t, "Program:" + p.name))),
  ];
}

/** The uses grouped by routine, in the order found. */
export function groupUses(uses: TagUse[]): { routine: string; ref: string; uses: TagUse[] }[] {
  const out: { routine: string; ref: string; uses: TagUse[] }[] = [];
  for (const u of uses) {
    const last = out[out.length - 1];
    if (last && last.ref === u.ref) last.uses.push(u);
    else out.push({ routine: u.routine, ref: u.ref, uses: [u] });
  }
  return out;
}

/** Does the use change the tag? A write, both, or an instruction whose
 * direction is not known (it may). */
export function writesTag(u: TagUse): boolean {
  return u.access === "write" || u.access === "read/write" || u.access === "?";
}

/** How a list shows what a use does to the tag: a codicon and a word. */
export function accessIcon(access: string | undefined): { icon: string; label: string } {
  switch (access) {
    case "read":
      return { icon: "eye", label: "reads" };
    case "write":
      return { icon: "edit", label: "writes" };
    case "read/write":
      return { icon: "arrow-swap", label: "reads and writes" };
    case "?":
      return { icon: "question", label: "direction not known" };
    case "":
      return { icon: "comment", label: "named in a comment" };
  }
  return { icon: "circle-outline", label: "" };
}

/** What a vscode://joyauto.vscode-iec/open link asks for: a routine of an
 * L5X, and the place in it to select. `routine` is a ref ("AOI:Mover/Logic"),
 * `file` the L5X (the one in front of you when absent), `line` a line of a
 * structured text routine, or `where` any place a search names ("rung 3",
 * "step S[1]", "transition T.0", "action A[2]"); `tag` is marked in it. */
export interface OpenLink {
  file?: string;
  routine: string;
  where?: string;
  tag?: string;
}

export function parseOpenLink(path: string, query: string): OpenLink | { error: string } {
  if (path !== "/open") return { error: `nautilus: unknown link ${path} (expected /open)` };
  const q = new URLSearchParams(query);
  const routine = q.get("routine")?.trim();
  if (!routine) return { error: "nautilus: the link names no routine (routine=Program:Name/Routine)" };
  let where = q.get("where")?.trim() || undefined;
  const line = q.get("line")?.trim();
  if (!where && line) {
    if (!/^[1-9][0-9]*$/.test(line)) return { error: `nautilus: line must be a number, not ${line}` };
    where = `line ${line}`;
  }
  if (where && !/^(rung|line|step|transition|action) /.test(where)) {
    return { error: `nautilus: where must start with rung, line, step, transition or action, not "${where}"` };
  }
  return { file: q.get("file") || undefined, routine, where, tag: q.get("tag") || undefined };
}

/** The use a link points at, in the shape the reveal of a search result takes. */
export function openLinkUse(link: OpenLink, ref: string): TagUse | undefined {
  if (!link.where) return undefined;
  return { ref, kind: link.where.split(" ")[0], where: link.where, text: "", line: 0, routine: "" };
}

/** The use after (1) or before (-1) the one shown, going round the list. */
export function stepIndex(at: number, count: number, delta: 1 | -1): number {
  return (at + delta + count) % count;
}

/** "3 uses in 2 routines", or what was asked for when nothing is found. */
export function refsSummary(r: TagRefs): string {
  if (!r.uses.length) return "no use found in the programs (Add-On Instruction bodies are not searched)";
  const n = groupUses(r.uses).length;
  const more = r.truncated ? " — list cut short" : "";
  return `${r.uses.length} use${r.uses.length === 1 ? "" : "s"} in ${n} routine${n === 1 ? "" : "s"}${more}`;
}
