// The Logix tree is how a Logix programmer finds a routine, so it has to
// hold every routine in every language — the view it replaces drew ladder
// only, and a program written in FBD looked like one NOP rung.

import { strict as assert } from "node:assert";
import { test } from "node:test";
import {
  Outline,
  TreeNode,
  descriptionMap,
  buildTree,
  groupUses,
  stepIndex,
  accessIcon,
  writesTag,
  markedName,
  useText,
  parseOpenLink,
  openLinkUse,
  refsArgs,
  refsSummary,
  tagPicks,
  drawable,
  aoiOf,
  graphFailure,
  inInstance,
  instanceChoices,
  resolveInstance,
  servedName,
  modelMessage,
  notDrawnMessage,
  outlineArgs,
  routineArgs,
  routinePicks,
  routineTitle,
  viewOf,
} from "./logixViewLogic";

// Modelled on `naut logix graph --list lang/l5x/testdata/logixview.L5X`,
// with an SFC routine added (the fixture has none).
const outline: Outline = {
  controller: "ViewDemo",
  tasks: [
    { name: "MainTask", type: "CONTINUOUS", programs: ["MainProgram"] },
    { name: "Fast", type: "PERIODIC", rateMs: 10, programs: ["aux"] },
  ],
  programs: [
    {
      name: "MainProgram",
      main: "MainRoutine",
      routines: [
        { name: "FlowLogic", type: "FBD", ref: "Program:MainProgram/FlowLogic", line: 162 },
        { name: "MainRoutine", type: "RLL", ref: "Program:MainProgram/MainRoutine", line: 150 },
        { name: "Totals", type: "ST", ref: "Program:MainProgram/Totals", line: 204 },
      ],
    },
    {
      name: "Aux",
      main: "Sequence",
      routines: [
        { name: "Sequence", type: "SFC", ref: "Program:Aux/Sequence", line: 240 },
        { name: "Tally", type: "RLL", ref: "Program:Aux/Tally", line: 245 },
      ],
    },
    { name: "Spare", main: "Main", disabled: true, routines: [{ name: "Main", type: "RLL", ref: "Program:Spare/Main", line: 258 }] },
  ],
  aois: [
    {
      name: "Scaler",
      revision: "1.0",
      routines: [
        { name: "Logic", type: "RLL", ref: "AOI:Scaler/Logic", line: 42 },
        { name: "Prescan", type: "ST", ref: "AOI:Scaler/Prescan", line: 59 },
      ],
      instances: [{ tag: "FlowScale" }, { tag: "TankScale", scope: "Program:MainProgram" }],
    },
  ],
};

function routinesUnder(nodes: TreeNode[]): string[] {
  return nodes.flatMap((n) => (n.kind === "routine" ? [n.routine.ref] : routinesUnder(n.children)));
}

test("the tree lists every routine in every language, AOIs included", () => {
  const refs = routinesUnder(buildTree(outline)).sort();
  assert.deepEqual(refs, [
    "AOI:Scaler/Logic",
    "AOI:Scaler/Prescan",
    "Program:Aux/Sequence",
    "Program:Aux/Tally",
    "Program:MainProgram/FlowLogic",
    "Program:MainProgram/MainRoutine",
    "Program:MainProgram/Totals",
    "Program:Spare/Main",
  ]);
});

test("tasks hold their programs in scan order; unscheduled programs and AOIs get folders", () => {
  const tree = buildTree(outline);
  assert.deepEqual(
    tree.map((n) => n.label),
    ["Tasks", "Unscheduled Programs", "Add-On Instructions"]
  );
  const tasks = tree[0].kind === "folder" ? tree[0].children : [];
  assert.deepEqual(
    tasks.map((t) => [t.label, t.kind === "task" ? t.description : "", t.kind === "task" ? t.children.map((p) => p.label) : []]),
    [
      ["MainTask", "Continuous", ["MainProgram"]],
      // A task names its programs case-insensitively, as Logix does.
      ["Fast", "Periodic, 10 ms", ["Aux"]],
    ]
  );
  const spare = tree[1].kind === "folder" ? tree[1].children[0] : undefined;
  assert.equal(spare?.label, "Spare");
  assert.equal(spare?.kind === "program" ? spare.description : "", "disabled");
  const aoi = tree[2].kind === "folder" ? tree[2].children[0] : undefined;
  assert.equal(aoi?.kind === "aoi" ? aoi.description : "", "v1.0");
});

test("a program lists its main routine first and marks it", () => {
  const tasks = buildTree(outline)[0];
  const main = tasks.kind === "folder" && tasks.children[0].kind === "task" ? tasks.children[0].children[0] : undefined;
  const rs = main && main.kind === "program" ? main.children : [];
  assert.deepEqual(
    rs.map((r) => (r.kind === "routine" ? [r.label, r.description, r.main] : [])),
    [
      ["MainRoutine", "RLL · main", true],
      ["FlowLogic", "FBD", false],
      ["Totals", "ST", false],
    ]
  );
});

test("no tasks and no AOIs: no empty folders", () => {
  const tree = buildTree({ controller: "X", tasks: [], programs: [{ name: "P", routines: [] }], aois: [] });
  assert.deepEqual(tree.map((n) => n.label), ["Unscheduled Programs"]);
});

test("the picker offers every routine, owner-qualified, saying what cannot be drawn (none today)", () => {
  const picks = routinePicks(outline).map((p) => [p.label, p.description]);
  assert.deepEqual(picks, [
    ["MainProgram/FlowLogic", "FBD"],
    ["MainProgram/MainRoutine", "RLL"],
    ["MainProgram/Totals", "ST"],
    ["Aux/Sequence", "SFC"],
    ["Aux/Tally", "RLL"],
    ["Spare/Main", "RLL"],
    ["AOI:Scaler/Logic", "RLL"],
    ["AOI:Scaler/Prescan", "ST"],
  ]);
});

test("ladder, FBD, ST and SFC are shown, each by its own view", () => {
  assert.equal(viewOf("RLL"), "ld");
  assert.equal(viewOf("rll"), "ld");
  assert.equal(viewOf("FBD"), "fbd");
  assert.equal(viewOf("fbd"), "fbd");
  assert.equal(viewOf("ST"), "st");
  assert.equal(viewOf("st"), "st");
  assert.equal(viewOf("SFC"), "sfc");
  assert.equal(viewOf("sfc"), "sfc");
  // A language a newer export might carry is listed and says so, not drawn.
  for (const t of ["", "XYZ"]) {
    assert.equal(viewOf(t), undefined, t);
    assert.equal(drawable(t), false, t);
  }
  assert.equal(drawable("ST"), true);
  assert.equal(drawable("SFC"), true);
  const other = { name: "Sequence", type: "XYZ", ref: "Program:Aux/Sequence", line: 1 };
  assert.match(notDrawnMessage(other), /Aux\/Sequence is XYZ \(XYZ\)/);
});
// The FBD preview takes a "model" message and the ladder view an
// "ldModel"; both read-only, and what was drawn is counted for the caller.
test("a routine's model goes to its own view, read-only", () => {
  const fbd = modelMessage("FBD", { nodes: [{}, {}, {}] }, "t");
  assert.deepEqual(fbd, { message: { type: "model", model: { nodes: [{}, {}, {}] }, title: "t", readOnly: true }, drawn: { elements: 3 } });
  const ld = modelMessage("RLL", { rungs: [{}] }, "t");
  assert.deepEqual(ld, { message: { type: "ldModel", model: { rungs: [{}] }, title: "t", readOnly: true }, drawn: { rungs: 1 } });
  assert.deepEqual(modelMessage("FBD", {}, "t").drawn, { elements: 0 });
  const sfc = modelMessage("SFC", { steps: [{}, {}] }, "t");
  assert.deepEqual(sfc, { message: { type: "sfcModel", model: { steps: [{}, {}] }, title: "t", readOnly: true }, drawn: { elements: 2 } });
});

test("titles drop Program: but keep AOI:", () => {
  assert.equal(routineTitle(outline.programs[0].routines[1]), "MainProgram/MainRoutine");
  assert.equal(routineTitle(outline.aois[0].routines[0]), "AOI:Scaler/Logic");
});

// Go's flag package stops at the first positional: -aois after "-" would
// be taken as the routine and the real ref as an extra argument.
test("CLI arguments put flags before the positionals", () => {
  assert.deepEqual(outlineArgs(), ["logix", "graph", "--list", "-"]);
  assert.deepEqual(routineArgs("AOI:Scaler/Logic"), ["logix", "graph", "-aois", "-", "AOI:Scaler/Logic"]);
});

// An older naut has no --list: say to update, not Go's flag error.
test("an older naut is told to update", () => {
  const old = "flag provided but not defined: -list\nUsage of logix graph:\n  -aois\n";
  assert.match(graphFailure(old, "exit 2"), /needs a newer naut/);
  assert.match(graphFailure("flag provided but not defined: -aois\n", "exit 2"), /needs a newer naut/);
  assert.equal(graphFailure("naut logix graph: something else\n", "exit 1"), "naut logix graph: something else");
  assert.equal(graphFailure("", "exit 1"), "exit 1");
});

// Studio lists a program under every task that scans it.
test("a program scanned by two tasks appears under both", () => {
  const two: Outline = {
    controller: "X",
    tasks: [
      { name: "A", type: "PERIODIC", rateMs: 50, programs: ["P"] },
      { name: "B", type: "EVENT", programs: ["P"] },
    ],
    programs: [{ name: "P", routines: [{ name: "R", type: "RLL", ref: "Program:P/R", line: 1 }] }],
    aois: [],
  };
  const tree = buildTree(two);
  assert.deepEqual(tree.map((n) => n.label), ["Tasks"]);
  const tasks = tree[0].kind === "folder" ? tree[0].children : [];
  assert.deepEqual(
    tasks.map((t) => [t.label, t.kind === "task" ? t.description : "", t.kind === "task" ? t.children.map((p) => p.label) : []]),
    [
      ["A", "Periodic, 50 ms", ["P"]],
      ["B", "Event", ["P"]],
    ]
  );
});

// The tag store serves a program's tag as Program_Tag (eip.Ident, which
// `naut logix serve` uses): the instance context has to name it that way.
test("servedName follows eip.Ident", () => {
  assert.equal(servedName("FlowScale"), "FlowScale");
  assert.equal(servedName("TankScale", "Program:MainProgram"), "MainProgram_TankScale");
  assert.equal(servedName("A__B", "Program:P-1"), "P_1_A_B");
  assert.equal(servedName("_x_"), "x");
  assert.equal(servedName("9Lives"), "Tag_9Lives");
});

test("an AOI's instances, an array's elements each one", () => {
  const o: Outline = {
    ...outline,
    aois: [{ name: "Scaler", routines: [], instances: [{ tag: "FlowScale" }, { tag: "TankScale", scope: "Program:MainProgram" }, { tag: "Bank", dims: "2" }] }],
  };
  assert.deepEqual(instanceChoices(o, "scaler"), [
    { label: "FlowScale", served: "FlowScale" },
    { label: "MainProgram.TankScale", served: "MainProgram_TankScale" },
    { label: "Bank[0]", served: "Bank[0]" },
    { label: "Bank[1]", served: "Bank[1]" },
  ]);
  assert.deepEqual(instanceChoices(o, "Nope"), []);
  assert.deepEqual(instanceChoices(undefined, "Scaler"), []);
  const big: Outline = { ...outline, aois: [{ name: "S", routines: [], instances: [{ tag: "B", dims: "1000" }] }] };
  assert.equal(instanceChoices(big, "S").length, 64, "a picker of thousands helps nobody");
});

test("aoiOf names an AOI routine's AOI, and nothing for a program's", () => {
  assert.equal(aoiOf(outline.aois[0].routines[0]), "Scaler");
  assert.equal(aoiOf(outline.programs[0].routines[0]), undefined);
});

// Read in an instance's context, the model's AOI scope names the instance;
// without one it is left alone, so it shows no values at all.
test("inInstance scopes a ladder's rungs and an FBD model to the instance", () => {
  const ld = { rungs: [{ scope: "AOI:Scaler", n: 1 }, { scope: "aoi:scaler" }, { scope: "Program:Main" }] };
  assert.deepEqual(inInstance(ld, "Scaler", "MainProgram_TankScale"), {
    rungs: [
      { scope: "AOI:Scaler@MainProgram_TankScale", n: 1 },
      { scope: "AOI:Scaler@MainProgram_TankScale" },
      { scope: "Program:Main" },
    ],
  });
  assert.deepEqual(inInstance({ scope: "AOI:Scaler", nodes: [] }, "Scaler", "FlowScale"), { scope: "AOI:Scaler@FlowScale", nodes: [] });
  assert.equal(inInstance(ld, "Scaler", undefined), ld, "no instance: unchanged");
  assert.deepEqual(inInstance({ scope: "AOI:Other" }, "Scaler", "X"), { scope: "AOI:Other" }, "another AOI's scope stays");
});

// A pick outlives nothing it should not: once the L5X no longer has that
// instance it is dropped (another tag may carry its name now); with one
// instance left that one is read; unknown outline keeps the pick.
test("resolveInstance keeps a pick the project still has, and only that", () => {
  const two: Outline = { ...outline, aois: [{ name: "Scaler", routines: [], instances: [{ tag: "FlowScale" }, { tag: "TankScale", scope: "Program:MainProgram" }] }] };
  const one: Outline = { ...outline, aois: [{ name: "Scaler", routines: [], instances: [{ tag: "FlowScale" }] }] };
  const tank = { label: "MainProgram.TankScale", served: "MainProgram_TankScale" };
  assert.deepEqual(resolveInstance(tank, two, "Scaler"), tank);
  assert.equal(resolveInstance(undefined, two, "Scaler"), undefined, "two and none picked: none");
  assert.deepEqual(resolveInstance(undefined, one, "Scaler"), { label: "FlowScale", served: "FlowScale" }, "the only one");
  assert.deepEqual(resolveInstance(tank, one, "Scaler"), { label: "FlowScale", served: "FlowScale" }, "a pick gone: the only one left");
  const none: Outline = { ...outline, aois: [{ name: "Scaler", routines: [], instances: [] }] };
  assert.equal(resolveInstance(tank, none, "Scaler"), undefined, "a pick gone and nothing left: none");
  assert.deepEqual(resolveInstance(tank, undefined, "Scaler"), tank, "outline unknown: keep it");
});

// ── tags, data types and I/O, the rest of the Controller Organizer ───────

const labels = (ns: TreeNode[]) => ns.map((n) => n.label);
const kids = (n: TreeNode | undefined): TreeNode[] => (n && "children" in n ? n.children : []);

test("a naut that predates tags, data types and modules adds no folders", () => {
  assert.ok(!labels(buildTree(outline)).some((l) => /Tags|Data Types|I\/O/.test(l)));
});

test("controller tags come first, program tags first in their program, with type and dimensions", () => {
  const tree = buildTree({
    ...outline,
    tags: [
      { name: "Speeds", dataType: "REAL", dims: "4", description: "setpoints" },
      { name: "Grid", dataType: "DINT", dims: "2 3" },
      { name: "Al", aliasFor: "Speeds[0]" },
    ],
    programs: outline.programs.map((p, i) => (i === 0 ? { ...p, tags: [{ name: "Loc", dataType: "BOOL" }] } : p)),
  });
  assert.equal(tree[0].label, "Controller Tags");
  const [speeds, grid, alias] = kids(tree[0]) as Extract<TreeNode, { kind: "node" }>[];
  assert.equal(speeds.description, "REAL[4] · setpoints");
  assert.equal(grid.description, "DINT[2,3]");
  assert.equal(alias.description, "alias of Speeds[0]");
  const prog = tree.flatMap(kids).flatMap(kids).find((n) => n.kind === "program" && n.label === outline.programs[0].name);
  assert.equal(kids(prog)[0].label, "Program Tags");
  assert.equal(kids(kids(prog)[0])[0].label, "Loc");
});

test("data types are split user / module-defined and list their members", () => {
  const tree = buildTree({
    ...outline,
    dataTypes: [
      { name: "Motor", user: true, members: [{ name: "Run", dataType: "BIT" }, { name: "Speeds", dataType: "REAL", dim: 4 }] },
      { name: "Card", user: false, members: [] },
    ],
  });
  const dt = tree.find((n) => n.label === "Data Types");
  assert.deepEqual(labels(kids(dt)), ["User-Defined", "Module-Defined"]);
  const motor = kids(kids(dt)[0])[0];
  assert.equal(motor.label, "Motor");
  assert.deepEqual(kids(motor).map((m) => [m.label, "description" in m ? m.description : ""]), [["Run", "BIT"], ["Speeds", "REAL[4]"]]);
});

test("I/O configuration nests modules under their parent; a module whose parent is missing stays a root", () => {
  const tree = buildTree({
    ...outline,
    modules: [
      { name: "Local", catalog: "5069-L320ERMS2" },
      { name: "Adapter", catalog: "1734-AENT/C", parent: "Local", address: "192.0.2.20" },
      { name: "Card1", catalog: "1734-IB8S/B", parent: "adapter", inhibited: true },
      { name: "Orphan", parent: "Gone" },
    ],
  });
  const io = tree.find((n) => n.label === "I/O Configuration");
  assert.deepEqual(labels(kids(io)), ["Local", "Orphan"]);
  const adapter = kids(kids(io)[0])[0];
  assert.equal("description" in adapter && adapter.description, "1734-AENT/C · 192.0.2.20");
  const card = kids(adapter)[0];
  assert.equal("description" in card && card.description, "1734-IB8S/B · inhibited");
});

// ── tag search and where-used ────────────────────────────────────────────

test("the tag picker lists controller tags then each program's, searchable by type and owner", () => {
  const picks = tagPicks({
    ...outline,
    tags: [{ name: "Speeds", dataType: "REAL", dims: "4", description: "setpoints" }, { name: "Al", aliasFor: "Speeds[0]" }],
    programs: outline.programs.map((p, i) => (i === 0 ? { ...p, tags: [{ name: "Loc", dataType: "BOOL" }] } : p)),
  });
  assert.deepEqual(
    picks.map((p) => [p.label, p.description, p.scope]),
    [
      ["Speeds", "REAL[4] · controller", undefined],
      ["Al", "alias of Speeds[0] · controller", undefined],
      ["Loc", `BOOL · ${outline.programs[0].name}`, `Program:${outline.programs[0].name}`],
    ]
  );
  assert.equal(picks[0].detail, "setpoints");
  assert.deepEqual(tagPicks(outline), []);
});

test("the uses query puts its flags before the positional, scope only for a program tag", () => {
  assert.deepEqual(refsArgs("Motor"), ["logix", "graph", "--refs", "Motor", "-"]);
  assert.deepEqual(refsArgs("Motor", "Program:P"), ["logix", "graph", "--refs", "Motor", "--scope", "Program:P", "-"]);
});

test("uses are grouped by routine and summarised, saying so when the list is cut", () => {
  const u = (ref: string, where: string) => ({ ref, kind: "rung", where, text: "", line: 1, routine: ref.slice(8) });
  const uses = [u("Program:P/A", "rung 1"), u("Program:P/A", "rung 4"), u("Program:P/B", "rung 0")];
  assert.deepEqual(groupUses(uses).map((g) => [g.routine, g.uses.length]), [["P/A", 2], ["P/B", 1]]);
  assert.equal(refsSummary({ tag: "T", uses }), "3 uses in 2 routines");
  assert.equal(refsSummary({ tag: "T", uses: uses.slice(0, 1), truncated: true }), "1 use in 1 routine — list cut short");
  assert.match(refsSummary({ tag: "T", uses: [] }), /no use found/);
});

test("accessIcon says what a use does, and copes with a naut that gives no access", () => {
  assert.deepEqual(accessIcon("write"), { icon: "edit", label: "writes" });
  assert.equal(accessIcon("read/write").label, "reads and writes");
  assert.equal(accessIcon("").icon, "comment");
  assert.deepEqual(accessIcon(undefined), { icon: "circle-outline", label: "" });
});

test("an open link names a routine and a place, and says what is wrong when it does not", () => {
  const ok = parseOpenLink("/open", "routine=AOI%3AMover%2FLogic&line=10&tag=ons_init&file=%2Fp%2Fa.L5X");
  assert.deepEqual(ok, { file: "/p/a.L5X", routine: "AOI:Mover/Logic", where: "line 10", tag: "ons_init" });
  assert.deepEqual(parseOpenLink("/open", "routine=Program:P/Lad&where=rung%203"), { file: undefined, routine: "Program:P/Lad", where: "rung 3", tag: undefined });
  assert.equal((parseOpenLink("/open", "routine=Program:P/Lad") as { where?: string }).where, undefined);
  assert.match((parseOpenLink("/open", "line=3") as { error: string }).error, /no routine/);
  assert.match((parseOpenLink("/open", "routine=R&line=x") as { error: string }).error, /must be a number/);
  assert.match((parseOpenLink("/open", "routine=R&where=cell%204") as { error: string }).error, /must start with/);
  assert.match((parseOpenLink("/elsewhere", "routine=R") as { error: string }).error, /unknown link/);
  assert.deepEqual(openLinkUse({ routine: "R", where: "step S[1]" }, "Program:P/R"), { ref: "Program:P/R", kind: "step", where: "step S[1]", text: "", line: 0, routine: "" });
  assert.equal(openLinkUse({ routine: "R" }, "Program:P/R"), undefined);
});

test("writesTag keeps the uses that may change the tag", () => {
  const u = (access?: string) => ({ ref: "r", kind: "rung", where: "rung 1", text: "", line: 1, routine: "r", access });
  assert.deepEqual(["write", "read/write", "?", "read", "", undefined].map((a) => writesTag(u(a))), [true, true, true, false, false, false]);
});

test("a use through an alias is marked and listed under the name the code writes", () => {
  const direct = { ref: "r", kind: "rung", where: "rung 1", text: "XIC(Panel)", line: 1, routine: "r" };
  const alias = { ...direct, text: "XIC(Start)", via: "alias Start", name: "Start" };
  assert.equal(markedName(direct, "Panel"), "Panel");
  assert.equal(markedName(alias, "Panel"), "Start");
  assert.equal(useText(direct), "XIC(Panel)");
  assert.equal(useText(alias), "(alias Start) XIC(Start)");
});

test("stepIndex goes round the uses in both directions", () => {
  assert.equal(stepIndex(0, 3, 1), 1);
  assert.equal(stepIndex(2, 3, 1), 0);
  assert.equal(stepIndex(0, 3, -1), 2);
  assert.equal(stepIndex(0, 1, 1), 0);
});

test("descriptionMap: a program tag shadows a controller tag, member comments are keyed by operand", () => {
  const o = {
    controller: "C",
    tasks: [],
    aois: [],
    tags: [{ name: "Level", description: "plant\nlevel" }, { name: "T1", comments: { ".DN": "done" } }],
    programs: [{ name: "P", routines: [], tags: [{ name: "Level", description: "local level" }] }],
  };
  assert.deepStrictEqual(descriptionMap(o, "Program:P/Main"), { level: "local level", "t1.dn": "done" });
  assert.strictEqual(descriptionMap(o, "AOI:A/Logic").level, "plant level");
});
