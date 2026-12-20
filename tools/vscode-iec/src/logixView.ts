// The Logix view: a Controller Organizer tree for the L5X in front of you,
// and each routine opened in its own read-only panel with the live-value
// overlay, the way Studio 5000 opens a routine in a tab.
//
// Everything reads the export through a LogixSource — the bytes plus when
// they were taken. Today that is the open L5X document; when the editor
// can upload what the controller is running, an upload is just another
// source, and nothing downstream changes. The decisions (CLI arguments,
// tree shape, what can be drawn) live in logixViewLogic.ts, untested
// code stays thin here.

import { execFile } from "child_process";
import * as vscode from "vscode";
import { cliCommand, cliExecOptions, cliMissingMessage, isMissing } from "./cli";
import { readOnlyDiagramMessage } from "./diagramSelection";
import { showError } from "./errorPopup";
import { attachLiveValues, buildWebviewHtml, webviewOptions } from "./fbdPreview";
import { isL5X } from "./l5xRouting";
import { LiveValues } from "./liveValues";
import { setLogixDocScope } from "./logixDocs";
import { LOGIX_SCHEME } from "./logixRules";
import {
  InstanceChoice,
  Outline,
  OutlineRoutine,
  aoiOf,
  inInstance,
  instanceChoices,
  resolveInstance,
  TreeNode,
  buildTree,
  drawable,
  graphFailure,
  modelMessage,
  descriptionMap,
  notDrawnMessage,
  outlineArgs,
  routineArgs,
  routinePicks,
  routineTitle,
  viewOf,
  TagRefs,
  TagUse,
  stepIndex,
  accessIcon,
  parseOpenLink,
  openLinkUse,
  refsArgs,
  tagPicks,
} from "./logixViewLogic";

/** Where the view's L5X comes from: a file now, an upload later. */
export interface LogixSource {
  /** Stable identity: panels and the tree key on it. */
  readonly key: string;
  /** For titles: the file name, or the controller an upload came from. */
  readonly label: string;
  /** The export, and when it was taken (undefined: as of now). */
  read(): Promise<{ l5x: string; at?: Date }>;
  /** Fires when the export changes (an edit, a new upload). */
  readonly onDidChange: vscode.Event<void>;
  /** Show a routine's source at a line, for what cannot be drawn yet.
   * Undefined when the source has no text to show (an upload). */
  reveal?(line: number): Promise<void>;
}

/** An L5X document open in the editor. */
class DocumentSource implements LogixSource {
  private readonly changed = new vscode.EventEmitter<void>();
  readonly onDidChange = this.changed.event;
  private readonly sub: vscode.Disposable;

  constructor(private readonly doc: vscode.TextDocument) {
    this.sub = vscode.workspace.onDidChangeTextDocument((e) => {
      if (e.document.uri.toString() === doc.uri.toString()) this.changed.fire();
    });
  }
  get key(): string {
    return this.doc.uri.toString();
  }
  get label(): string {
    return this.doc.uri.path.split("/").pop() ?? "L5X";
  }
  async read(): Promise<{ l5x: string }> {
    return { l5x: this.doc.getText() };
  }
  async reveal(line: number): Promise<void> {
    // Opened as text explicitly: the L5X's default editor is the ladder.
    const pos = new vscode.Position(Math.max(0, line - 1), 0);
    await vscode.window.showTextDocument(this.doc, { selection: new vscode.Range(pos, pos), preview: false });
  }
  dispose(): void {
    this.sub.dispose();
    this.changed.dispose();
  }
}

/** Run `naut <args>` with the export on stdin; parse its JSON answer. */
function runGraph(args: string[], l5x: string): Promise<{ value?: unknown; error?: string }> {
  const cli = cliCommand();
  return new Promise((resolve) => {
    const child = execFile(cli, args, cliExecOptions({ maxBuffer: 64 * 1024 * 1024 }), (err, stdout, stderr) => {
      try {
        const parsed = JSON.parse(stdout) as { error?: string };
        if (parsed && typeof parsed === "object" && typeof parsed.error === "string") return resolve({ error: parsed.error });
        return resolve({ value: parsed });
      } catch {
        // fall through
      }
      if (isMissing(err)) return resolve({ error: cliMissingMessage(cli) });
      resolve({ error: graphFailure(String(stderr ?? ""), err ? String(err) : `naut ${args.join(" ")}: empty output`) });
    });
    child.stdin?.end(l5x);
  });
}

type Item = TreeNode & { source: LogixSource };

/** What opening a routine did: drew this many rungs, revealed a panel
 * already open, or why it drew nothing. */
export type OpenResult = { rungs?: number; elements?: number; lines?: number; revealed?: boolean; error?: string; instance?: string };

const ST_SCHEME = LOGIX_SCHEME;

/** The tree, for whichever L5X is in front of you. */
/** The uses of the tag last searched, by routine: Studio 5000's cross
 * reference window, in the side bar. A click goes to the use. */
type RefGroup = { kind: "group"; routine: string; items: RefUse[] };
type RefUse = { kind: "use"; use: TagUse; index: number; group: RefGroup };
type RefNode = RefGroup | RefUse;

class RefsTree implements vscode.TreeDataProvider<RefNode> {
  private readonly changed = new vscode.EventEmitter<RefNode | undefined>();
  readonly onDidChangeTreeData = this.changed.event;
  groups: RefGroup[] = [];
  uses: RefUse[] = [];

  set(refs: TagRefs): void {
    this.groups = [];
    this.uses = [];
    for (const g of refs.groups ?? []) {
      const group: RefGroup = { kind: "group", routine: g.routine, items: [] };
      for (const use of g.uses) {
        const node: RefUse = { kind: "use", use, index: this.uses.length, group };
        group.items.push(node);
        this.uses.push(node);
      }
      this.groups.push(group);
    }
    this.changed.fire(undefined);
  }

  getTreeItem(n: RefNode): vscode.TreeItem {
    if (n.kind === "group") {
      const item = new vscode.TreeItem(n.routine, vscode.TreeItemCollapsibleState.Expanded);
      item.description = `${n.items.length}`;
      item.iconPath = new vscode.ThemeIcon("symbol-event");
      return item;
    }
    const text = n.use.label ?? n.use.text;
    const item = new vscode.TreeItem(n.use.where, vscode.TreeItemCollapsibleState.None);
    item.description = text;
    item.iconPath = new vscode.ThemeIcon(accessIcon(n.use.access));
    item.tooltip = new vscode.MarkdownString().appendText(`${n.use.does ? n.use.does + ": " : ""}${text}`);
    item.command = { command: "nautilus.logix.goToUse", title: "Go to this use", arguments: [n.index] };
    return item;
  }

  getChildren(n?: RefNode): RefNode[] {
    if (!n) return this.groups;
    return n.kind === "group" ? n.items : [];
  }

  getParent(n: RefNode): RefNode | undefined {
    return n.kind === "use" ? n.group : undefined;
  }
}

class OutlineTree implements vscode.TreeDataProvider<Item> {
  private readonly changed = new vscode.EventEmitter<Item | undefined>();
  readonly onDidChangeTreeData = this.changed.event;
  source?: LogixSource;
  outline?: Outline;
  error?: string;

  private gen = 0;
  private debounce?: NodeJS.Timeout;

  /** Outline `source` (none: empty the tree). The previous outline stays
   * up until the new one arrives, so a reload never flashes an empty
   * tree; a newer load wins over a slower older one. */
  async load(source: LogixSource | undefined): Promise<void> {
    if (this.debounce) clearTimeout(this.debounce);
    const gen = ++this.gen;
    if (source !== this.source) {
      this.outline = undefined;
      this.error = undefined;
    }
    this.source = source;
    // Show the view at once, while a large export is read, instead of only
    // when it is done: an outline that never arrives left it hidden.
    void vscode.commands.executeCommand("setContext", "nautilus.logixOutline.active", !!source);
    if (source && !this.outline && !this.error) this.changed.fire(undefined);
    let outline: Outline | undefined;
    let error: string | undefined;
    if (source) {
      const { l5x } = await source.read();
      const res = await runGraph(outlineArgs(), l5x);
      if (gen !== this.gen) return;
      if (res.error) error = res.error;
      else outline = res.value as Outline;
    }
    this.outline = outline;
    this.error = error;
    void vscode.commands.executeCommand("setContext", "nautilus.logixOutline.active", !!source);
    this.changed.fire(undefined);
  }

  /** A reload after an edit: once typing pauses, not per keystroke. */
  reloadSoon(): void {
    if (this.debounce) clearTimeout(this.debounce);
    const source = this.source;
    this.debounce = setTimeout(() => void this.load(source), 250);
  }

  getChildren(el?: Item): Item[] {
    const source = this.source;
    if (!source) return [];
    if (!el) {
      if (this.error) {
        return [{ kind: "folder", label: this.error, children: [], source }];
      }
      return this.outline ? buildTree(this.outline).map((n) => ({ ...n, source })) : [{ kind: "folder", label: "Reading the project…", children: [], source }];
    }
    return el.kind === "routine" ? [] : el.children.map((n) => ({ ...n, source }));
  }

  getTreeItem(el: Item): vscode.TreeItem {
    if (el.kind === "routine") {
      const item = new vscode.TreeItem(el.label, vscode.TreeItemCollapsibleState.None);
      item.description = el.description;
      item.iconPath = new vscode.ThemeIcon(el.main ? "star-full" : drawable(el.routine.type) ? "symbol-event" : "circle-slash");
      item.tooltip = `${routineTitle(el.routine)} (${el.routine.type}) — line ${el.routine.line}`;
      item.command = { command: "nautilus.logix.openRoutine", title: "Open", arguments: [el.routine, el.source] };
      return item;
    }
    if (el.kind === "node") {
      const item = new vscode.TreeItem(el.label, el.children.length ? vscode.TreeItemCollapsibleState.Collapsed : vscode.TreeItemCollapsibleState.None);
      item.description = el.description;
      item.tooltip = el.tooltip;
      item.iconPath = new vscode.ThemeIcon(el.icon);
      return item;
    }
    const open = el.kind === "folder" || el.kind === "task" ? vscode.TreeItemCollapsibleState.Expanded : vscode.TreeItemCollapsibleState.Collapsed;
    const item = new vscode.TreeItem(el.label, el.children.length ? open : vscode.TreeItemCollapsibleState.None);
    if (el.kind !== "folder") item.description = el.description;
    item.iconPath = new vscode.ThemeIcon(
      el.kind === "task" ? "watch" : el.kind === "program" ? "folder" : el.kind === "aoi" ? "symbol-class" : this.error ? "error" : "list-tree"
    );
    return item;
  }
}

/** One read-only diagram panel per routine (ladder or FBD, by its
 * language), re-rendered when the source
 * changes, with the live overlay. A panel outlives its source: reopening
 * the same L5X re-points it at the new one. */
class RoutinePanels implements vscode.Disposable {
  private readonly panels = new Map<
    string,
    {
      panel: vscode.WebviewPanel;
      point: (s: LogixSource) => Promise<OpenResult>;
      aoi?: string;
      sourceKey: () => string;
      source: () => LogixSource;
      post: () => Promise<OpenResult>;
    }
  >();
  /** The instance each AOI's routines read, by source key + "#" + AOI
   * (lowercased): shared by all of that AOI's open routines, as an IDE's
   * instance context is. */
  private readonly chosen = new Map<string, InstanceChoice>();
  /** The AOI routine (panel or ST editor) in front of you, for "Pick AOI
   * Instance…": by its key. */
  private activeAoi?: { aoi: string; key: string; source: () => LogixSource };
  /** ST routines open as read-only documents (scheme nautilus-logix), by
   * the same key as panels. */
  private readonly stDocs = new Map<
    string,
    {
      uri: vscode.Uri;
      aoi?: string;
      sourceKey: () => string;
      source: () => LogixSource;
      post: () => Promise<OpenResult>;
      dispose: () => void; // its source subscription and pending refresh
    }
  >();
  private readonly stText = new Map<string, string>(); // uri → text
  private readonly stChanged = new vscode.EventEmitter<vscode.Uri>();
  /** ST documents whose language is being set: VS Code closes and
   * reopens them, and that close is not the user's. */
  private readonly reopening = new Set<string>();
  private readonly subs: vscode.Disposable[] = [];

  constructor(
    private readonly context: vscode.ExtensionContext,
    private readonly outlineOf: (s: LogixSource) => Outline | undefined,
    private readonly live?: LiveValues
  ) {
    const changed = this.stChanged;
    const text = this.stText;
    this.subs.push(
      changed,
      // Read-only by construction: a content provider's documents take no
      // edits, so a Logix ST routine is viewed, never changed, here.
      vscode.workspace.registerTextDocumentContentProvider(ST_SCHEME, {
        onDidChange: changed.event,
        provideTextDocumentContent: (uri) => text.get(uri.toString()) ?? "",
      }),
      vscode.window.onDidChangeActiveTextEditor((ed) => {
        const k = ed && this.stKeyOf(ed.document.uri);
        if (k) {
          const d = this.stDocs.get(k)!;
          this.focus(k, d.aoi, d.source);
        }
      }),
      vscode.workspace.onDidCloseTextDocument((doc) => {
        const k = this.stKeyOf(doc.uri);
        if (!k) return;
        if (this.reopening.has(doc.uri.toString())) return; // setting its language
        this.forgetST(k, doc.uri);
      })
    );
  }

  /** An ST routine's document closed for good: forget it and its scope. */
  private forgetST(k: string, uri: vscode.Uri): void {
    this.stDocs.get(k)?.dispose();
    this.stDocs.delete(k);
    this.stText.delete(uri.toString());
    setLogixDocScope(uri.toString(), undefined);
    if (this.activeAoi?.key === k) {
      this.activeAoi = undefined;
      void vscode.commands.executeCommand("setContext", "nautilus.logixAoiPanel", false);
    }
  }

  /** Code of an SFC step as a read-only ST document beside its chart. */
  private async openCode(key: string, title: string, code: string): Promise<void> {
    const name = title.replace(/[^\w.\[\]-]/g, "_");
    const uri = vscode.Uri.from({ scheme: ST_SCHEME, path: `/${name}.st`, query: `action=${key}` });
    this.stText.set(uri.toString(), code + "\n");
    this.stChanged.fire(uri);
    const doc = await vscode.workspace.openTextDocument(uri);
    await vscode.window.showTextDocument(doc, { viewColumn: vscode.ViewColumn.Beside, preview: true });
  }

  private stKeyOf(uri: vscode.Uri): string | undefined {
    if (uri.scheme !== ST_SCHEME) return undefined;
    for (const [k, d] of this.stDocs) if (d.uri.toString() === uri.toString()) return k;
    return undefined;
  }

  /** A routine came to the front: "Pick AOI Instance…" acts on it. */
  private focus(key: string, aoi: string | undefined, source: () => LogixSource): void {
    this.activeAoi = aoi ? { aoi, key, source } : undefined;
    void vscode.commands.executeCommand("setContext", "nautilus.logixAoiPanel", !!aoi);
  }

  /** The instance an AOI's routine reads, kept in `chosen`. */
  private instanceFor(source: LogixSource, aoi: string): InstanceChoice | undefined {
    const k = source.key + "#" + aoi.toLowerCase();
    const inst = resolveInstance(this.chosen.get(k), this.outlineOf(source), aoi);
    if (inst) this.chosen.set(k, inst);
    else this.chosen.delete(k);
    return inst;
  }

  /** An ST routine: its text in a read-only document, its scope for the
   * live pills (an AOI's: the instance picked; none: no values). */
  /** Show one use of a tag in a routine already opened: an ST line is
   * selected, a diagram scrolls to the rung or step and highlights it. */
  async reveal(source: LogixSource, r: OutlineRoutine, use: TagUse, tag: string): Promise<void> {
    if (viewOf(r.type) === "st") {
      const editor = vscode.window.activeTextEditor;
      const line = Number(/^line (\d+)$/.exec(use.where)?.[1]) - 1;
      if (!editor || editor.document.uri.scheme !== ST_SCHEME || !(line >= 0 && line < editor.document.lineCount)) return;
      const range = editor.document.lineAt(line).range;
      editor.selection = new vscode.Selection(range.start, range.end);
      editor.revealRange(range, vscode.TextEditorRevealType.InCenter);
      return;
    }
    const entry = this.panels.get(source.key + "#" + r.ref.toLowerCase());
    await entry?.panel.webview.postMessage({ type: "reveal", kind: use.kind, where: use.where, tag });
  }

  private async openST(source: LogixSource, r: OutlineRoutine, key: string): Promise<OpenResult> {
    const existing = this.stDocs.get(key);
    let entry = existing;
    if (!entry) {
      let current = source;
      const aoi = aoiOf(r);
      const uri = vscode.Uri.from({ scheme: ST_SCHEME, path: "/" + routineTitle(r).replace(/:/g, "-"), query: current.key });
      const post = async (): Promise<OpenResult> => {
        const { l5x } = await current.read();
        const res = await runGraph(routineArgs(r.ref), l5x);
        if (res.error) return { error: res.error };
        const view = res.value as { text?: string; scope?: string; locals?: string[] };
        const inst = aoi ? this.instanceFor(current, aoi) : undefined;
        const scope = aoi ? (inst ? `AOI:${aoi}@${inst.served}` : `AOI:${aoi}`) : view.scope;
        this.stText.set(uri.toString(), view.text ?? "");
        this.stChanged.fire(uri);
        setLogixDocScope(uri.toString(), scope, aoi ? [] : (view.locals ?? []));
        return { lines: (view.text ?? "").split("\n").length - 1, ...(inst ? { instance: inst.label } : {}) };
      };
      let debounce: NodeJS.Timeout | undefined;
      const sub = source.onDidChange(() => {
        if (debounce) clearTimeout(debounce);
        debounce = setTimeout(() => void post(), 250);
      });
      const dispose = () => {
        if (debounce) clearTimeout(debounce);
        sub.dispose();
      };
      entry = { uri, aoi, sourceKey: () => current.key, source: () => current, post, dispose };
      this.stDocs.set(key, entry);
    }
    const res = await entry.post();
    if (res.error) return res;
    const opened = await vscode.workspace.openTextDocument(entry.uri);
    let doc = opened;
    if (opened.languageId !== "logix-st") {
      this.reopening.add(entry.uri.toString());
      try {
        doc = await vscode.languages.setTextDocumentLanguage(opened, "logix-st");
      } finally {
        this.reopening.delete(entry.uri.toString());
      }
    }
    await vscode.window.showTextDocument(doc, { preview: false });
    this.focus(key, entry.aoi, entry.source);
    return existing ? { ...res, revealed: true } : res;
  }

  /** Read an AOI's routines in an instance's context (by its label, or a
   * picker over the outline's instances), and redraw them. */
  async pickInstance(label?: string): Promise<OpenResult | undefined> {
    const a = this.activeAoi;
    if (!a) {
      void showError("nautilus: open an Add-On Instruction's routine first");
      return { error: "no AOI routine in front" };
    }
    const source = a.source(); // the panel's source now: it may have been re-pointed
    const choices = instanceChoices(this.outlineOf(source), a.aoi);
    if (choices.length === 0) {
      void showError(`nautilus: nothing in this project is an instance of ${a.aoi}`);
      return { error: "no instances" };
    }
    const choice =
      label !== undefined
        ? choices.find((c) => c.label.toLowerCase() === label.toLowerCase())
        : (await vscode.window.showQuickPick(
            choices.map((c) => ({ label: c.label, choice: c })),
            { title: `Read ${a.aoi} in the context of…` }
          ))?.choice;
    if (!choice) return label !== undefined ? { error: `no instance ${label}` } : undefined;
    this.chosen.set(source.key + "#" + a.aoi.toLowerCase(), choice);
    let last: OpenResult | undefined;
    for (const p of [...this.panels.values(), ...this.stDocs.values()]) {
      if (p.aoi?.toLowerCase() === a.aoi.toLowerCase() && p.sourceKey() === source.key) last = await p.post();
    }
    return last;
  }

  /** Open (or reveal) a routine. Resolves to what was drawn: the rung
   * count, or why nothing was (also shown in the panel). */
  async open(source: LogixSource, r: OutlineRoutine): Promise<OpenResult> {
    if (!drawable(r.type)) {
      const SHOW = "Show in L5X";
      void vscode.window.showInformationMessage(notDrawnMessage(r), ...(source.reveal ? [SHOW] : [])).then((pick) => {
        if (pick === SHOW) void source.reveal?.(r.line);
      });
      return { error: notDrawnMessage(r) };
    }
    const key = source.key + "#" + r.ref.toLowerCase();
    if (viewOf(r.type) === "st") return this.openST(source, r, key);
    const existing = this.panels.get(key);
    if (existing) {
      existing.panel.reveal();
      // In front now: don't wait for the view-state event to say so, or a
      // pick made right after the reveal acts on the panel before it.
      this.focus(key, existing.aoi, existing.source);
      const res = await existing.point(source);
      return res.error ? res : { revealed: true };
    }
    const panel = vscode.window.createWebviewPanel(
      "nautilus.logixRoutine",
      routineTitle(r),
      vscode.ViewColumn.Active,
      { ...webviewOptions(this.context.extensionUri), retainContextWhenHidden: true }
    );
    panel.webview.html = buildWebviewHtml(panel.webview, this.context.extensionUri, { takeFocus: true });
    let current = source;
    let gen = 0;
    const aoi = aoiOf(r);
    // An AOI's routine reads one instance: the one picked for this AOI, or
    // the only one there is. None picked among several: no values, and
    // the title says to pick one.
    const instance = (): InstanceChoice | undefined => {
      if (!aoi) return undefined;
      const k = current.key + "#" + aoi.toLowerCase();
      const inst = resolveInstance(this.chosen.get(k), this.outlineOf(current), aoi);
      if (inst) this.chosen.set(k, inst);
      else this.chosen.delete(k);
      return inst;
    };
    const post = async (): Promise<OpenResult> => {
      const mine = ++gen;
      const { l5x } = await current.read();
      const res = await runGraph(routineArgs(r.ref), l5x);
      if (mine !== gen) return { revealed: true }; // a newer render is on its way
      const inst = instance();
      const context = !aoi ? "" : inst ? ` — in ${inst.label}` : " — pick an instance to see values";
      const title = `${current.label} — ${routineTitle(r)}${context}`;
      if (res.error) {
        void panel.webview.postMessage({ type: "error", message: res.error, title, lang: viewOf(r.type) ?? "ld" });
        return { error: res.error };
      }
      const model = aoi ? inInstance(res.value, aoi, inst?.served) : res.value;
      const { message, drawn } = modelMessage(r.type, model, title);
      const outline = this.outlineOf(current);
      if (outline) {
        const show = vscode.workspace.getConfiguration("nautilus").get<boolean>("diagram.showDescriptions", true);
        void panel.webview.postMessage({ type: "descriptions", descriptions: descriptionMap(outline, r.ref), show });
      }
      void panel.webview.postMessage(message);
      return { ...drawn, ...(inst ? { instance: inst.label } : {}) };
    };
    let debounce: NodeJS.Timeout | undefined;
    let changeSub: vscode.Disposable | undefined;
    const point = (s: LogixSource): Promise<OpenResult> => {
      if (s === current && changeSub) return Promise.resolve({ revealed: true });
      current = s;
      changeSub?.dispose();
      changeSub = s.onDidChange(() => {
        if (debounce) clearTimeout(debounce);
        debounce = setTimeout(() => void post(), 250);
      });
      return post();
    };
    const sourceOf = () => current;
    this.panels.set(key, { panel, point, aoi, sourceKey: () => current.key, source: sourceOf, post });
    const viewState = panel.onDidChangeViewState(() => {
      if (panel.active) this.focus(key, aoi, sourceOf);
    });
    this.focus(key, aoi, sourceOf);
    const msgSub = panel.webview.onDidReceiveMessage((msg: { type?: string; title?: string; code?: string }) => {
      // An SFC action's code, beside the chart.
      if (msg?.type === "openAction") return void this.openCode(key, msg.title ?? "action", msg.code ?? "");
      // Read-only and scoped: no live write from here, whatever arrives.
      if (readOnlyDiagramMessage(panel, msg)) return;
      if (msg?.type === "toggleLive") void vscode.commands.executeCommand("nautilus.liveValues.toggle");
      else if (msg?.type === "ldEdit" || msg?.type === "edit") {
        void vscode.window.showInformationMessage("nautilus: a Logix routine is read-only here.");
      }
      // "ldFbTypes" goes unanswered on purpose: it asks for the instances of
      // nautilus FUNCTION_BLOCK bodies drawn in the ladder, and a Logix rung
      // has none (an AOI's body opens as its own routine, read in the
      // instance context "Pick AOI Instance…" sets).
    });
    panel.onDidDispose(() => {
      if (debounce) clearTimeout(debounce);
      changeSub?.dispose();
      msgSub.dispose();
      viewState.dispose();
      this.panels.delete(key);
      if (this.activeAoi?.key === key) {
        this.activeAoi = undefined;
        void vscode.commands.executeCommand("setContext", "nautilus.logixAoiPanel", false);
      }
    });
    attachLiveValues(this.live, panel);
    readOnlyDiagramMessage(panel, { type: "diagramSelection" }); // focused means "a diagram, no tag"
    return point(source);
  }

  dispose(): void {
    for (const p of [...this.panels.values()]) p.panel.dispose();
    for (const d of this.stDocs.values()) d.dispose();
    for (const sub of this.subs) sub.dispose();
  }
}

/** The L5X document in front of you: a text editor or the ladder editor. */
/** The L5X in front of you, as a file: its editor, or its diagram tab. */
function activeL5XUri(): vscode.Uri | undefined {
  const ed = vscode.window.activeTextEditor?.document;
  if (ed && isL5X(ed.uri.path)) return ed.uri;
  const input = vscode.window.tabGroups.activeTabGroup.activeTab?.input;
  if ((input instanceof vscode.TabInputText || input instanceof vscode.TabInputCustom) && isL5X(input.uri.path)) return input.uri;
  return undefined;
}

function activeL5XDocument(): vscode.TextDocument | undefined {
  const ed = vscode.window.activeTextEditor?.document;
  if (ed && isL5X(ed.uri.path)) return ed;
  const input = vscode.window.tabGroups.activeTabGroup.activeTab?.input;
  if (input instanceof vscode.TabInputCustom && isL5X(input.uri.path)) {
    return vscode.workspace.textDocuments.find((d) => d.uri.toString() === input.uri.toString());
  }
  return undefined;
}

export function registerLogixView(context: vscode.ExtensionContext, live?: LiveValues): void {
  const tree = new OutlineTree();
  const panels = new RoutinePanels(context, (s) => (tree.source === s ? tree.outline : undefined), live);
  const sources = new Map<string, DocumentSource>();
  const refsTree = new RefsTree();
  const refsView = vscode.window.createTreeView("nautilusLogixRefs", { treeDataProvider: refsTree, showCollapseAll: true });
  // The tag last searched, and whether the list keeps only the writes.
  let searched: { s: LogixSource; tag: string; scope?: string; routines: ReturnType<typeof routinePicks> } | undefined;
  let writesOnly = false;
  // Ask naut for the uses of the last search (all, or those that write the
  // tag: its own rule) and fill the Tag Uses view and what F4 steps through.
  const showUses = async (): Promise<TagRefs | undefined> => {
    if (!searched) return undefined;
    const { s, tag, scope, routines } = searched;
    const { l5x } = await s.read();
    const res = await runGraph(refsArgs(tag, scope, writesOnly), l5x);
    if (res.error) {
      void showError(`nautilus: ${res.error}`);
      return undefined;
    }
    const refs = res.value as TagRefs;
    found = refs.uses.length ? { s, tag, uses: refs.uses, routines, at: 0 } : undefined;
    refsTree.set(refs);
    refsView.title = "Tag Uses";
    refsView.description = `${tag}${scope ? " (" + scope.replace(/^Program:/, "") + ")" : ""}`;
    refsView.message = refs.summary;
    void vscode.commands.executeCommand("setContext", "nautilus.logixUses", refs.uses.length > 1);
    return refs;
  };
  // The uses of the tag last searched, to step through them (F4, Shift+F4).
  let found: { s: LogixSource; tag: string; uses: TagUse[]; routines: ReturnType<typeof routinePicks>; at: number } | undefined;
  const goToUse = async (i: number): Promise<void> => {
    if (!found) return;
    found.at = i;
    const use = found.uses[i];
    const routine = found.routines.find((r) => r.routine.ref === use.ref)?.routine;
    if (!routine) return;
    const opened = await panels.open(found.s, routine);
    if (opened.error) return;
    const node = refsTree.uses[i];
    if (node) void Promise.resolve(refsView.reveal(node, { select: true, focus: false, expand: true })).catch(() => undefined);
    await panels.reveal(found.s, routine, use, use.mark ?? found.tag);
    vscode.window.setStatusBarMessage(`${found.tag}: use ${i + 1} of ${found.uses.length}`, 3000);
  };
  const stepUse = async (delta: 1 | -1): Promise<void> => {
    if (found) await goToUse(stepIndex(found.at, found.uses.length, delta));
  };
  const sourceFor = (doc: vscode.TextDocument): DocumentSource => {
    let s = sources.get(doc.uri.toString());
    if (!s) {
      s = new DocumentSource(doc);
      sources.set(doc.uri.toString(), s);
      s.onDidChange(() => {
        if (tree.source === s) tree.reloadSoon();
      });
    }
    return s;
  };
  // Follow the L5X in front of you; keep the last one while you work in
  // something else (a routine panel, the Live Values view).
  const follow = async (): Promise<void> => {
    const uri = activeL5XUri();
    if (!uri) return;
    // A diagram tab can be up before its document is known to the extension
    // (a window restored with the L5X open): ask for it rather than wait for
    // an event that may not come, which left the view empty.
    let doc = vscode.workspace.textDocuments.find((d) => !d.isClosed && d.uri.toString() === uri.toString());
    if (!doc) {
      try {
        doc = await vscode.workspace.openTextDocument(uri);
      } catch {
        return;
      }
    }
    const s = sourceFor(doc);
    if (tree.source !== s) void tree.load(s);
  };
  context.subscriptions.push(
    vscode.window.registerTreeDataProvider("nautilusLogix", tree),
    refsView,
    panels,
    vscode.window.onDidChangeActiveTextEditor(() => void follow()),
    vscode.window.tabGroups.onDidChangeTabs(() => void follow()),
    vscode.workspace.onDidOpenTextDocument((d) => {
      if (isL5X(d.uri.path)) void follow();
    }),
    vscode.workspace.onDidCloseTextDocument((doc) => {
      const s = sources.get(doc.uri.toString());
      if (!s) return;
      sources.delete(doc.uri.toString());
      s.dispose();
      if (tree.source !== s) return;
      // Fall back to another L5X still open, if there is one.
      const other = vscode.workspace.textDocuments.find((d) => !d.isClosed && d !== doc && isL5X(d.uri.path));
      void tree.load(other ? sourceFor(other) : undefined).then(() => follow());
    }),
    // From the tree: (routine, source). From the Command Palette: a
    // picker over the L5X in front of you. With a ref string ("Program:
    // MainProgram/MainRoutine"): that routine of the L5X in front of you,
    // for links and the end-to-end test.
    vscode.commands.registerCommand(
      "nautilus.logix.openRoutine",
      async (r?: OutlineRoutine | string, source?: LogixSource): Promise<OpenResult | undefined> => {
        if (r && typeof r === "object" && source) return panels.open(source, r);
        const doc = activeL5XDocument();
        const s = doc ? sourceFor(doc) : tree.source;
        if (!s) {
          void showError("nautilus: open an .L5X file first");
          return { error: "no L5X" };
        }
        if (tree.source !== s || !tree.outline) await tree.load(s);
        if (!tree.outline) {
          void showError(`nautilus: ${tree.error ?? "the L5X has no outline"}`);
          return { error: tree.error ?? "no outline" };
        }
        const picks = routinePicks(tree.outline);
        if (typeof r === "string") {
          const hit = picks.find((p) => p.routine.ref.toLowerCase() === r.toLowerCase());
          if (!hit) {
            void showError(`nautilus: ${s.label} has no routine ${r}`);
            return { error: `no routine ${r}` };
          }
          return panels.open(s, hit.routine);
        }
        const pick = await vscode.window.showQuickPick(picks, {
          title: `Open Logix Routine — ${s.label}`,
          matchOnDescription: true,
        });
        return pick ? panels.open(s, pick.routine) : undefined;
      }
    ),
    // Find a tag by name, then where it is used. With a tag name (and a
    // scope for a program's own tag): straight to its uses.
    vscode.commands.registerCommand("nautilus.logix.findTag", async (tag?: string, scope?: string): Promise<TagRefs | undefined> => {
      const doc = activeL5XDocument();
      const s = doc ? sourceFor(doc) : tree.source;
      if (!s) {
        void showError("nautilus: open an .L5X file first");
        return undefined;
      }
      if (tree.source !== s || !tree.outline) await tree.load(s);
      const outline = tree.outline;
      if (!outline) {
        void showError(`nautilus: ${tree.error ?? "the L5X has no outline"}`);
        return undefined;
      }
      if (!tag) {
        const picks = tagPicks(outline);
        if (!picks.length) {
          void showError("nautilus: this L5X lists no tags (or the naut CLI predates tag listing: run nautilus: Install or Update the naut CLI)");
          return undefined;
        }
        const chosen = await vscode.window.showQuickPick(picks, {
          title: `Find Logix Tag — ${s.label}`,
          placeHolder: "Type part of a tag name, type or program",
          matchOnDescription: true,
          matchOnDetail: true,
        });
        if (!chosen) return undefined;
        tag = chosen.tag;
        scope = chosen.scope;
      }
      searched = { s, tag, scope, routines: routinePicks(outline) };
      writesOnly = false;
      void vscode.commands.executeCommand("setContext", "nautilus.logixWritesOnly", false);
      const refs = await showUses();
      if (refs?.uses.length) await goToUse(0);
      else await vscode.commands.executeCommand("nautilusLogixRefs.focus");
      return refs;
    }),
    // vscode://joyauto.vscode-iec/open?routine=AOI:Mover/Logic&line=10: open
    // a routine of an L5X and select a place in it, from outside VS Code (an
    // agent, a script, a link in a note).
    vscode.window.registerUriHandler({
      handleUri: async (uri) => {
        const link = parseOpenLink(uri.path, uri.query);
        if ("error" in link) {
          void showError(link.error);
          return;
        }
        let doc = activeL5XDocument();
        if (link.file) {
          // An open document first (same path), so a file that only this window
          // can reach is not looked for elsewhere; then the disk.
          const want = link.file.replace(/\\/g, "/").toLowerCase();
          doc = vscode.workspace.textDocuments.find((d) => !d.isClosed && d.uri.path.toLowerCase().endsWith(want.replace(/^[a-z]:/, "")));
          if (!doc) {
            const target = vscode.Uri.file(link.file);
            try {
              await vscode.workspace.fs.stat(target);
              doc = await vscode.workspace.openTextDocument(target);
            } catch {
              void showError(`nautilus: ${link.file} is not on the machine of this VS Code window`);
              return;
            }
          }
        }
        const s = doc ? sourceFor(doc) : tree.source;
        if (!s) {
          void showError("nautilus: open an .L5X file first, or give file=");
          return;
        }
        if (tree.source !== s || !tree.outline) await tree.load(s);
        const routine = tree.outline && routinePicks(tree.outline).find((p) => p.routine.ref.toLowerCase() === link.routine.toLowerCase())?.routine;
        if (!routine) {
          void showError(`nautilus: ${s.label} has no routine ${link.routine}`);
          return;
        }
        const opened = await panels.open(s, routine);
        const use = openLinkUse(link, routine.ref);
        if (!opened.error && use) await panels.reveal(s, routine, use, link.tag ?? "");
      },
    }),
    vscode.commands.registerCommand("nautilus.logix.writesOnly", () => {
      writesOnly = true;
      void vscode.commands.executeCommand("setContext", "nautilus.logixWritesOnly", true);
      void showUses();
    }),
    vscode.commands.registerCommand("nautilus.logix.allUses", () => {
      writesOnly = false;
      void vscode.commands.executeCommand("setContext", "nautilus.logixWritesOnly", false);
      void showUses();
    }),
    vscode.commands.registerCommand("nautilus.logix.goToUse", (i: number) => goToUse(i)),
    vscode.commands.registerCommand("nautilus.logix.nextUse", () => stepUse(1)),
    vscode.commands.registerCommand("nautilus.logix.previousUse", () => stepUse(-1)),
    // Read an AOI's routines in one instance's context: a picker, or (for
    // links and the end-to-end test) the instance's label.
    vscode.commands.registerCommand("nautilus.logix.pickInstance", (label?: string) => panels.pickInstance(label)),
    { dispose: () => sources.forEach((s) => s.dispose()) }
  );
  void follow();
}
