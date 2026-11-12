import * as vscode from "vscode";
import * as fsp from "fs/promises";
import * as path from "path";
import { CDS } from "./cds";
import {
  CdsRepository,
  CdsWorkflowRun,
  CdsWorkflowRunJob,
  CdsWorkflowRunResult,
  CdsWorkflowRunStep,
} from "./cds/models";

/** Number of runs fetched per page. */
const RUN_PAGE_SIZE = 15;

interface RunPage {
  runs: RunItem[];
  offset: number;
  hasMore: boolean;
}

// ─── Tree item classes ───────────────────────────────────────────────────────

export class RepoItem extends vscode.TreeItem {
  readonly kind = "repo" as const;
  constructor(
    public readonly displayName: string,
    public readonly cdsDir: string | undefined,
    public readonly repoRoot: string | undefined,
    public readonly cdsRepo: CdsRepository | undefined,
  ) {
    super(displayName, vscode.TreeItemCollapsibleState.Collapsed);
    this.id = `repo:${cdsRepo?.id ?? repoRoot ?? displayName}:${repoRoot ?? "remote"}`;
    this.description = cdsRepo
      ? `${cdsRepo.repoName}  •  ${cdsRepo.vcsName}`
      : cdsDir
        ? "local only"
        : undefined;
    this.tooltip = cdsRepo
      ? `${cdsRepo.repoName} (${cdsRepo.vcsName})\nProject: ${cdsRepo.projectKey}`
      : (repoRoot ?? displayName);
    this.iconPath = new vscode.ThemeIcon(
      cdsRepo && cdsDir ? "repo-forked" : cdsRepo ? "cloud" : "folder-opened",
    );
    this.contextValue =
      cdsRepo && cdsDir
        ? "cdsRepoWorkspace"
        : cdsRepo
          ? "cdsRepoCds"
          : "cdsRepoLocal";
  }
}

export class WorkflowItem extends vscode.TreeItem {
  readonly kind = "workflow" as const;
  constructor(
    public readonly displayLabel: string,
    public readonly cdsWorkflowName: string,
    public readonly filePath: string | undefined,
    public readonly repo: RepoItem,
  ) {
    super(displayLabel, vscode.TreeItemCollapsibleState.Collapsed);
    this.id = `wf:${repo.id}:${cdsWorkflowName}`;
    this.description = filePath
      ? path.relative(repo.repoRoot ?? "", filePath)
      : undefined;
    this.tooltip = filePath ?? cdsWorkflowName;
    this.iconPath = new vscode.ThemeIcon(
      filePath ? "file-code" : "symbol-event",
    );
    this.contextValue = repo.cdsRepo ? "cdsWorkflow" : "cdsWorkflowLocal";
    if (filePath) {
      this.command = {
        command: "vscode.open",
        title: "Open Workflow File",
        arguments: [vscode.Uri.file(filePath)],
      };
    }
  }
}

const STATUS_ICONS: Record<string, { icon: string; color: string }> = {
  success: { icon: "pass-filled", color: "charts.green" },
  fail: { icon: "error", color: "charts.red" },
  failed: { icon: "error", color: "charts.red" },
  building: { icon: "sync~spin", color: "charts.blue" },
  crafting: { icon: "sync~spin", color: "charts.blue" },
  pending: { icon: "clock", color: "charts.yellow" },
  waiting: { icon: "clock", color: "charts.yellow" },
  blocked: { icon: "lock", color: "charts.yellow" },
  skipped: { icon: "circle-slash", color: "disabledForeground" },
  stopped: { icon: "circle-slash", color: "charts.orange" },
  cancelled: { icon: "circle-slash", color: "disabledForeground" },
};

function statusIcon(status: string): vscode.ThemeIcon {
  const lc = status.toLowerCase();
  const entry = STATUS_ICONS[lc];
  if (entry) {
    return new vscode.ThemeIcon(entry.icon, new vscode.ThemeColor(entry.color));
  }
  return new vscode.ThemeIcon("circle-outline");
}

function runContextValue(status: string): string {
  const lc = status.toLowerCase();
  if (lc === "building" || lc === "pending" || lc === "waiting") {
    return "cdsRunBuilding";
  }
  if (lc === "fail" || lc === "failed") {
    return "cdsRunFailed";
  }
  if (lc === "success") {
    return "cdsRunSuccess";
  }
  return "cdsRunDone";
}

function relativeTime(iso: string): string {
  if (!iso) {
    return "";
  }
  const diff = Date.now() - new Date(iso).getTime();
  if (isNaN(diff) || diff < 0) {
    return "just now";
  }
  const s = Math.floor(diff / 1000);
  if (s < 60) {
    return `${s}s ago`;
  }
  const m = Math.floor(s / 60);
  if (m < 60) {
    return `${m}m ago`;
  }
  const h = Math.floor(m / 60);
  if (h < 24) {
    return `${h}h ago`;
  }
  return `${Math.floor(h / 24)}d ago`;
}

function isZeroTime(value: unknown): boolean {
  return !value || String(value).startsWith("0001-01-01T00:00:00");
}

function stepStatus(status: Record<string, any> | undefined): string | undefined {
  if (!status) {
    return undefined;
  }
  const conclusion = status["conclusion"] || status["outcome"];
  if (conclusion) {
    return conclusion;
  }
  // A step with a start time and no end time is currently running.
  if (!isZeroTime(status["started"]) && isZeroTime(status["ended"])) {
    return "Building";
  }
  return undefined;
}

function mapRunJob(raw: Record<string, any>): CdsWorkflowRunJob {
  const jobDef = raw["job"] ?? {};
  const rawSteps: Record<string, any>[] = Array.isArray(jobDef["steps"]) ? jobDef["steps"] : [];
  const stepsStatus: Record<string, any> = raw["steps_status"] ?? {};
  const steps: CdsWorkflowRunStep[] = [];

  rawSteps.forEach((step, index) => {
    const id = step?.["id"] || `step-${index}`;
    steps.push({
      name: step?.["id"] || `Step ${index + 1}`,
      logName: id,
      status: stepStatus(stepsStatus[id]),
    });
  });

  for (let i = rawSteps.length - 1; i >= 0; i--) {
    const id = rawSteps[i]?.["id"] || `step-${i}`;
    const logName = `Post-${id}`;
    if (stepsStatus[logName]) {
      steps.push({
        name: `Post ${rawSteps[i]?.["id"] || `Step ${i + 1}`}`,
        logName,
        status: stepStatus(stepsStatus[logName]),
      });
    }
  }

  const matrix = raw["matrix"] && Object.keys(raw["matrix"]).length > 0
    ? raw["matrix"]
    : undefined;

  return {
    id: raw["id"] ?? "",
    jobId: raw["job_id"] ?? "",
    status: raw["status"] ?? "",
    retry: Number(raw["retry"] ?? 0),
    matrix,
    gate: jobDef["gate"] || undefined,
    steps,
  };
}

const RESULT_ICONS: Record<string, string> = {
  variable: "symbol-variable",
  docker: "server",
  deployment: "rocket",
  debian: "package",
  helm: "package",
  generic: "file",
  tests: "beaker",
  coverage: "graph",
  release: "tag",
  staticFiles: "files",
  python: "file-code",
  npm: "package",
  maven: "package",
  gradle: "package",
};

/** Result types that do not point to a downloadable file. */
const NON_FILE_RESULT_TYPES = new Set(["variable", "docker", "deployment"]);

const TEXT_FILE_EXTENSIONS = new Set([
  ".txt", ".log", ".json", ".xml", ".yaml", ".yml", ".md", ".csv",
  ".html", ".htm", ".ini", ".conf", ".cfg", ".sh", ".bash", ".py",
  ".go", ".c", ".cc", ".cpp", ".h", ".hpp", ".toml", ".sql", ".diff",
  ".patch", ".js", ".ts", ".css",
]);

/** Largest text file that is downloaded for a preview, in bytes. */
export const RESULT_PREVIEW_MAX_SIZE = 2 * 1024 * 1024;

function resultIcon(type: string): vscode.ThemeIcon {
  return new vscode.ThemeIcon(RESULT_ICONS[type] ?? "archive");
}

function resultDisplayName(result: CdsWorkflowRunResult): string {
  const separator = result.name.indexOf(":");
  if (separator >= 0 && separator < result.name.length - 1) {
    return result.name.substring(separator + 1);
  }
  return result.label || result.name || result.id;
}

export function resultFileName(result: CdsWorkflowRunResult): string | undefined {
  const rawName = result.detail?.["name"]
    ?? result.artifactManagerMetadata?.["name"]
    ?? result.artifactManagerMetadata?.["path"];
  if (!rawName) {
    return undefined;
  }
  return String(rawName).split("/").pop() || undefined;
}

function resultSize(result: CdsWorkflowRunResult): number | undefined {
  const size = Number(result.detail?.["size"]);
  return Number.isFinite(size) && size >= 0 ? size : undefined;
}

export function isFileResult(result: CdsWorkflowRunResult): boolean {
  return !NON_FILE_RESULT_TYPES.has(result.type);
}

export function isTextResult(result: CdsWorkflowRunResult): boolean {
  const fileName = resultFileName(result);
  if (!fileName) {
    return false;
  }
  const dot = fileName.lastIndexOf(".");
  return dot >= 0 && TEXT_FILE_EXTENSIONS.has(fileName.substring(dot).toLowerCase());
}

export function canPreviewResultContent(result: CdsWorkflowRunResult): boolean {
  const size = resultSize(result);
  return isTextResult(result) && (size === undefined || size <= RESULT_PREVIEW_MAX_SIZE);
}

function mapRunResult(raw: Record<string, any>): CdsWorkflowRunResult {
  const type = String(raw["type"] ?? "");
  const detail = raw["detail"] ?? {};
  const data = detail["data"] && typeof detail["data"] === "object" ? detail["data"] : {};
  const metadata = raw["metadata"] && typeof raw["metadata"] === "object"
    ? raw["metadata"]
    : undefined;
  return {
    id: raw["id"] ?? "",
    type,
    name: raw["identifier"] || `${type}:${data["name"] ?? raw["id"] ?? ""}`,
    label: raw["label"] || undefined,
    status: raw["status"] || undefined,
    detailType: detail["type"] || undefined,
    detail: data,
    metadata,
    artifactManagerMetadata: raw["artifact_manager_metadata"] ?? undefined,
    artifactManagerIntegrationName: raw["artifact_manager_integration_name"] ?? undefined,
  };
}

const ACTIVE_STATUSES = new Set(["", "Blocked", "Building", "Waiting", "Scheduling", "Retrying"]);

export function isTerminatedStatus(status: string): boolean {
  return !ACTIVE_STATUSES.has(status);
}

/** A terminated job can be restarted (the run itself must also be terminated). */
function canRerunJob(job: CdsWorkflowRunJob): boolean {
  if (!isTerminatedStatus(job.status)) {
    return false;
  }
  // The API refuses to restart a skipped job that is not a gate.
  return job.status !== "Skipped" || !!job.gate;
}

function matrixKey(job: CdsWorkflowRunJob): string {
  if (!job.matrix) {
    return "";
  }
  return Object.keys(job.matrix)
    .sort()
    .map((key) => `${key}=${job.matrix![key]}`)
    .join(",");
}

function jobLabel(job: CdsWorkflowRunJob): string {
  const key = matrixKey(job);
  return key ? `${job.jobId} (${key})` : job.jobId;
}

/** Keep the latest retry of each job (and of each matrix variant). */
function dedupeRunJobs(jobs: CdsWorkflowRunJob[]): CdsWorkflowRunJob[] {
  const latest = new Map<string, CdsWorkflowRunJob>();
  for (const job of jobs) {
    const key = `${job.jobId}:${matrixKey(job)}`;
    const previous = latest.get(key);
    if (!previous || (job.retry ?? 0) >= (previous.retry ?? 0)) {
      latest.set(key, job);
    }
  }
  return [...latest.values()];
}

export class RunItem extends vscode.TreeItem {
  readonly kind = "run" as const;
  constructor(
    public readonly run: CdsWorkflowRun,
    public readonly workflow: WorkflowItem,
  ) {
    const refName = run.ref || "";
    const shortCommit = run.commit ? run.commit.substring(0, 7) : "";
    const ago = run.started ? relativeTime(run.started) : "";

    // Label: #number  ago
    super(`#${run.runNumber}  ${ago}`, vscode.TreeItemCollapsibleState.Collapsed);
    this.id = `run:${run.id}`;

    // Description: branch:ref  commit:sha
    const descParts: string[] = [];
    if (refName) { descParts.push(`branch:${refName}`); }
    if (shortCommit) { descParts.push(`commit:${shortCommit}`); }
    this.description = descParts.join("  ");

    this.tooltip = [
      `Run #${run.runNumber}`,
      `Status: ${run.status}`,
      refName ? `Ref: ${refName}` : "",
      run.commit ? `Commit: ${run.commit}` : "",
      run.username ? `By: ${run.username}` : "",
      run.started ? `Started: ${run.started}` : "",
    ]
      .filter(Boolean)
      .join("\n");
    this.iconPath = statusIcon(run.status);
    this.contextValue = runContextValue(run.status);
    this.command = {
      command: "vscode-cds.expandRun",
      title: "Expand run",
      arguments: [this],
    };
  }
}

/** A job of a workflow run. Expanding it lists the job steps. */
export class JobItem extends vscode.TreeItem {
  readonly kind = "job" as const;
  constructor(
    public readonly job: CdsWorkflowRunJob,
    public readonly run: RunItem,
  ) {
    super(
      jobLabel(job),
      job.steps.length > 0
        ? vscode.TreeItemCollapsibleState.Collapsed
        : vscode.TreeItemCollapsibleState.None,
    );
    this.id = `job:${run.id}:${job.id}`;
    this.description = job.status;
    this.tooltip = `Job ${jobLabel(job)}\nStatus: ${job.status}`;
    this.iconPath = statusIcon(job.status);
    this.contextValue = canRerunJob(job) ? "cdsJobDone" : "cdsJob";
    if (job.steps.length > 0) {
      this.command = {
        command: "vscode-cds.expandJob",
        title: "Expand job",
        arguments: [this],
      };
    }
  }
}

/** A step of a workflow run job. Clicking it opens its log. */
export class StepItem extends vscode.TreeItem {
  readonly kind = "step" as const;
  constructor(
    public readonly step: CdsWorkflowRunStep,
    public readonly job: JobItem,
  ) {
    super(step.name, vscode.TreeItemCollapsibleState.None);
    this.id = `step:${job.id}:${step.logName}`;
    this.description = step.status ?? "";
    this.tooltip = `Step ${step.name}${step.status ? `\nStatus: ${step.status}` : ""}\nClick to show logs`;
    this.iconPath = statusIcon(step.status ?? "");
    this.contextValue = "cdsStep";
    this.command = {
      command: "vscode-cds.showStepLogs",
      title: "Show step logs",
      arguments: [this],
    };
  }
}

/** Group item listing the jobs of a run. */
export class JobsGroupItem extends vscode.TreeItem {
  readonly kind = "jobsGroup" as const;
  constructor(
    public readonly jobs: CdsWorkflowRunJob[],
    public readonly run: RunItem,
  ) {
    super("Jobs", vscode.TreeItemCollapsibleState.Collapsed);
    this.id = `jobs:${run.id}`;
    this.description = jobs.length > 0 ? `${jobs.length}` : "none";
    this.tooltip = "Jobs of this workflow run";
    this.iconPath = new vscode.ThemeIcon("checklist");
    this.contextValue = "cdsJobsGroup";
  }
}

/** Group item listing the results produced by a run. */
export class ResultsGroupItem extends vscode.TreeItem {
  readonly kind = "resultsGroup" as const;
  constructor(
    public readonly results: CdsWorkflowRunResult[],
    public readonly run: RunItem,
  ) {
    super("Results", vscode.TreeItemCollapsibleState.Collapsed);
    this.id = `results:${run.id}`;
    this.description = results.length > 0 ? `${results.length}` : "none";
    this.tooltip = "Results produced by this workflow run";
    this.iconPath = new vscode.ThemeIcon("archive");
    this.contextValue = "cdsResultsGroup";
  }
}

/** A result produced by a workflow run. Clicking it previews or downloads it. */
export class ResultItem extends vscode.TreeItem {
  readonly kind = "result" as const;
  constructor(
    public readonly result: CdsWorkflowRunResult,
    public readonly run: RunItem,
  ) {
    super(resultDisplayName(result), vscode.TreeItemCollapsibleState.None);
    this.id = `result:${run.id}:${result.id}`;
    this.description = result.type;
    const tooltip = [
      result.name,
      `Type: ${result.type}`,
      result.status ? `Status: ${result.status}` : "",
      result.label ? result.label : "",
      isFileResult(result) ? "Click to download" : "Click to preview",
    ].filter(Boolean);
    this.tooltip = tooltip.join("\n");
    this.iconPath = resultIcon(result.type);
    this.contextValue = isFileResult(result) ? "cdsResultFile" : "cdsResult";
    this.command = {
      command: "vscode-cds.openResult",
      title: isFileResult(result) ? "Download result" : "Preview result",
      arguments: [this],
    };
  }
}

/** Placeholder shown when a run has no job. */
export class NoJobsItem extends vscode.TreeItem {
  readonly kind = "noJobs" as const;
  constructor() {
    super("No jobs found", vscode.TreeItemCollapsibleState.None);
    this.iconPath = new vscode.ThemeIcon("info");
  }
}

/** Placeholder shown when a run has no result. */
export class NoResultsItem extends vscode.TreeItem {
  readonly kind = "noResults" as const;
  constructor() {
    super("No results found", vscode.TreeItemCollapsibleState.None);
    this.iconPath = new vscode.ThemeIcon("info");
  }
}

/** Tree item that loads the next page of runs when clicked. */
export class LoadMoreItem extends vscode.TreeItem {
  readonly kind = "loadMore" as const;
  constructor(public readonly workflow: WorkflowItem) {
    super("Load more...", vscode.TreeItemCollapsibleState.None);
    this.id = `loadmore:${workflow.id}`;
    this.description = "older runs";
    this.tooltip = "Load older workflow runs";
    this.iconPath = new vscode.ThemeIcon("ellipsis");
    this.command = {
      command: "vscode-cds.loadMoreRuns",
      title: "Load more runs",
      arguments: [workflow],
    };
  }
}

/** Placeholder shown when a workflow has no run to display. */
export class NoRunsItem extends vscode.TreeItem {
  readonly kind = "noRuns" as const;
  constructor() {
    super("No runs found", vscode.TreeItemCollapsibleState.None);
    this.iconPath = new vscode.ThemeIcon("info");
  }
}

// ─── Provider ────────────────────────────────────────────────────────────────

type TreeNode =
  | RepoItem
  | WorkflowItem
  | RunItem
  | JobsGroupItem
  | ResultsGroupItem
  | JobItem
  | StepItem
  | ResultItem
  | NoJobsItem
  | NoResultsItem
  | LoadMoreItem
  | NoRunsItem
  | SeparatorItem;

/** Visual separator in the tree view. */
class SeparatorItem extends vscode.TreeItem {
  constructor(label = "────────────────") {
    super(label, vscode.TreeItemCollapsibleState.None);
    this.id = "separator:local-repos";
    this.description = "other workspace repos";
    this.iconPath = new vscode.ThemeIcon("dash");
  }
}

/** Placeholder item shown when no CDS project is selected. */
class NoProjectItem extends vscode.TreeItem {
  constructor() {
    super("Select a CDS project to browse workflows", vscode.TreeItemCollapsibleState.None);
    this.iconPath = new vscode.ThemeIcon("info");
    this.command = {
      command: "vscode-cds.setCurrentProject",
      title: "Select CDS project",
    };
  }
}

export class WorkflowViewProvider implements vscode.TreeDataProvider<TreeNode>, vscode.Disposable {
  private readonly _onDidChangeTreeData = new vscode.EventEmitter<
    TreeNode | undefined | null | void
  >();
  readonly onDidChangeTreeData = this._onDidChangeTreeData.event;

  // Current project key (set externally via setProjectKey)
  private projectKey: string | undefined;

  // Promise-based caches — undefined = not started yet
  private repoPromise: Promise<TreeNode[]> | undefined;
  private workflowPromises = new Map<string, Promise<WorkflowItem[]>>();

  // Run pages, keyed by workflow tree id
  private runPages = new Map<string, RunPage>();
  private runPagePromises = new Map<string, Promise<RunPage>>();
  private loadingMore = new Set<string>();
  private runPageEpoch = 0;
  private runPageGenerations = new Map<string, number>();

  // Jobs and results of a run, keyed by run tree id
  private runChildrenPromises = new Map<string, Promise<TreeNode[]>>();

  // Workflow names discovered per CDS repo (projectKey:repoId -> Set<workflowName>)
  private discoveredWorkflows = new Map<string, Promise<string[]>>();

  constructor() {
    /* initial load on first getChildren */
  }

  dispose(): void {
    this._onDidChangeTreeData.dispose();
  }

  /** Update the active project and refresh the tree. */
  setProjectKey(projectKey: string | undefined): void {
    if (this.projectKey !== projectKey) {
      this.projectKey = projectKey;
      this.refresh();
    }
  }

  getTreeItem(element: TreeNode): vscode.TreeItem {
    return element;
  }

  getChildren(element?: TreeNode): vscode.ProviderResult<TreeNode[]> {
    if (!element) {
      if (!this.repoPromise) {
        this.repoPromise = this.buildRepoList().catch((err) => {
          this.repoPromise = undefined;
          throw err;
        });
      }
      return this.repoPromise.then((items) =>
        items.length > 0 ? items : [new NoProjectItem()],
      );
    }
    if (element instanceof RepoItem) {
      if (!this.workflowPromises.has(element.id!)) {
        const p = this.buildWorkflowList(element).catch((err) => {
          this.workflowPromises.delete(element.id!);
          throw err;
        });
        this.workflowPromises.set(element.id!, p);
      }
      return this.workflowPromises.get(element.id!)!;
    }
    if (element instanceof WorkflowItem) {
      if (!this.runPages.has(element.id!)) {
        return this.ensureRunPage(element).then(() => this.renderRunNodes(element));
      }
      return this.renderRunNodes(element);
    }
    if (element instanceof RunItem) {
      return this.getRunChildren(element);
    }
    if (element instanceof JobsGroupItem) {
      if (element.jobs.length === 0) {
        return [new NoJobsItem()];
      }
      return element.jobs.map((job) => new JobItem(job, element.run));
    }
    if (element instanceof ResultsGroupItem) {
      if (element.results.length === 0) {
        return [new NoResultsItem()];
      }
      return element.results.map((result) => new ResultItem(result, element.run));
    }
    if (element instanceof JobItem) {
      return element.job.steps.map((step) => new StepItem(step, element));
    }
    return [];
  }

  refresh(): void {
    this.runPageEpoch++;
    this.runPageGenerations.clear();
    this.repoPromise = undefined;
    this.workflowPromises.clear();
    this.runPages.clear();
    this.runPagePromises.clear();
    this.loadingMore.clear();
    this.runChildrenPromises.clear();
    this.discoveredWorkflows.clear();
    this._onDidChangeTreeData.fire();
  }

  /** Refresh only a single workflow's run list (after stop / restart). */
  refreshRuns(wf: WorkflowItem): void {
    this.clearRunPages(wf.id!);
    this.runChildrenPromises.clear();
    this._onDidChangeTreeData.fire(wf);
  }

  /** Refresh the jobs and results of a single run (and their statuses). */
  refreshRunJobs(runItem: RunItem): void {
    this.runChildrenPromises.delete(runItem.id!);
    this._onDidChangeTreeData.fire(runItem);
  }
  /** Append the next page of older runs to a workflow. */
  async loadMore(wf: WorkflowItem): Promise<void> {
    const key = wf.id!;
    const page = this.runPages.get(key);
    if (!page || !page.hasMore || this.loadingMore.has(key)) {
      return;
    }

    this.loadingMore.add(key);
    try {
      const epoch = this.runPageEpoch;
      const generation = this.runPageGenerations.get(key) ?? 0;
      const next = await this.getRunPage(wf, page.offset);
      // The page may have been dropped or refreshed while the request was in flight.
      if (
        this.runPageEpoch !== epoch
        || (this.runPageGenerations.get(key) ?? 0) !== generation
        || this.runPages.get(key) !== page
      ) {
        return;
      }

      // A run started between the two requests shifts the offset, so the API can
      // return runs that are already displayed. Do not append them twice.
      const known = new Set(page.runs.map((run) => run.run.id));
      const newRuns = next.runs.filter((run) => !known.has(run.run.id));
      page.runs.push(...newRuns);
      page.offset = next.offset;
      page.hasMore = next.hasMore;
      this._onDidChangeTreeData.fire(wf);
    } finally {
      this.loadingMore.delete(key);
    }
  }

  // ─── Private helpers ──────────────────────────────────────────────────────

  private async buildRepoList(): Promise<TreeNode[]> {
    // Use the cached project key (set by onProjectChanged event)
    const projectKey = this.projectKey;
    if (!projectKey) {
      return [];
    }

    // 1. Scan workspace folders for .cds directories
    const cdsDirs: Array<{ cdsDir: string; repoRoot: string }> = [];
    for (const folder of vscode.workspace.workspaceFolders ?? []) {
      for (const d of await this.findCdsDirs(folder.uri.fsPath)) {
        cdsDirs.push({ cdsDir: d, repoRoot: path.dirname(d) });
      }
    }

    // 2. Get CDS repos for the selected project
    let cdsRepos: CdsRepository[] = [];
    try {
      cdsRepos = await CDS.listRepositories(projectKey);
    } catch {
      // cdsctl may not be available — continue with local-only items
    }

    // 3. Match workspace dirs to CDS repos by git remote URL
    // A single CDS repo can only be matched once to avoid duplicate tree IDs.
    const matchedIds = new Set<string>();
    const inProjectWorkspace: RepoItem[] = [];  // repos in workspace AND in project
    const localOnly: RepoItem[] = [];           // repos in workspace but NOT in project
    for (const { cdsDir, repoRoot } of cdsDirs) {
      const dirName = path.basename(repoRoot);
      const remoteSlug = await this.getGitRemoteSlug(repoRoot);
      const cdsRepo = cdsRepos.find(
        (r) =>
          !matchedIds.has(r.id) &&
          this.matchesRepo(r, dirName, remoteSlug),
      );
      if (cdsRepo) {
        matchedIds.add(cdsRepo.id);
        inProjectWorkspace.push(new RepoItem(dirName, cdsDir, repoRoot, cdsRepo));
      } else {
        localOnly.push(new RepoItem(dirName, cdsDir, repoRoot, undefined));
      }
    }

    // 4. CDS repos not found in workspace (remote only)
    const cdsOnlyItems = cdsRepos
      .filter((r) => !matchedIds.has(r.id))
      .map((r) => new RepoItem(r.repoName, undefined, undefined, r));

    // Order: 1) project repos in workspace, 2) project repos remote, 3) separator + local-only
    const result: TreeNode[] = [...inProjectWorkspace, ...cdsOnlyItems];
    if (localOnly.length > 0) {
      result.push(new SeparatorItem());
      result.push(...localOnly);
    }
    return result;
  }

  private async buildWorkflowList(repo: RepoItem): Promise<WorkflowItem[]> {
    const workflows: WorkflowItem[] = [];
    const seen = new Set<string>();

    // Local .cds/workflows/ YAML files take priority
    if (repo.cdsDir) {
      const workflowsDir = path.join(repo.cdsDir, "workflows");
      for (const filePath of await this.scanYamlFiles(workflowsDir)) {
        const wfName = path.basename(filePath).replace(/\.(yaml|yml)$/, "");
        if (!seen.has(wfName)) {
          seen.add(wfName);
          workflows.push(
            new WorkflowItem(path.basename(filePath), wfName, filePath, repo),
          );
        }
      }
    }

    // For CDS-only repos (not in workspace): discover workflows scoped to this
    // specific repo. Workspace repos use local YAML files as the source of truth.
    if (repo.cdsRepo && !repo.cdsDir) {
      const { projectKey, vcsName, repoName, id: repoId } = repo.cdsRepo;
      const cacheKey = `${projectKey}:${repoId}`;
      if (!this.discoveredWorkflows.has(cacheKey)) {
        this.discoveredWorkflows.set(
          cacheKey,
          CDS.discoverRepoWorkflowNames(projectKey, vcsName, repoName),
        );
      }
      const names = await this.discoveredWorkflows.get(cacheKey)!;
      for (const name of names) {
        if (!seen.has(name)) {
          seen.add(name);
          workflows.push(new WorkflowItem(name, name, undefined, repo));
        }
      }
    }

    return workflows;
  }

  private clearRunPages(workflowId: string): void {
    this.runPageGenerations.set(
      workflowId,
      (this.runPageGenerations.get(workflowId) ?? 0) + 1,
    );
    this.runPages.delete(workflowId);
    this.loadingMore.delete(workflowId);
    for (const key of [...this.runPagePromises.keys()]) {
      if (key.startsWith(`${workflowId}:`)) {
        this.runPagePromises.delete(key);
      }
    }
  }

  private getRunChildren(runItem: RunItem): Promise<TreeNode[]> {
    const key = runItem.id!;
    let promise = this.runChildrenPromises.get(key);
    if (!promise) {
      promise = this.buildRunChildren(runItem).catch((err) => {
        this.runChildrenPromises.delete(key);
        throw err;
      });
      this.runChildrenPromises.set(key, promise);
    }
    return promise;
  }

  private async buildRunChildren(runItem: RunItem): Promise<TreeNode[]> {
    const repo = runItem.workflow.repo.cdsRepo;
    if (!repo) {
      return [];
    }
    const payload = await CDS.getWorkflowRun(repo.projectKey, runItem.run.id);
    if (!payload) {
      return [new ResultsGroupItem([], runItem), new JobsGroupItem([], runItem)];
    }
    const jobs = dedupeRunJobs((payload.jobs ?? []).map((raw) => mapRunJob(raw)));
    const results = (payload.results ?? []).map((raw) => mapRunResult(raw));
    return [
      new ResultsGroupItem(results, runItem),
      new JobsGroupItem(jobs, runItem),
    ];
  }

  private async ensureRunPage(wf: WorkflowItem): Promise<void> {
    const key = wf.id!;
    if (this.runPages.has(key)) {
      return;
    }
    const epoch = this.runPageEpoch;
    const generation = this.runPageGenerations.get(key) ?? 0;
    const page = await this.getRunPage(wf, 0);
    // A refresh may have invalidated this response while it was in flight.
    if (
      this.runPageEpoch !== epoch
      || (this.runPageGenerations.get(key) ?? 0) !== generation
    ) {
      return;
    }
    this.runPages.set(key, page);
  }

  private getRunPage(wf: WorkflowItem, offset: number): Promise<RunPage> {
    const key = `${wf.id}:${offset}`;
    let promise = this.runPagePromises.get(key);
    if (!promise) {
      promise = this.fetchRunPage(wf, offset).finally(() => {
        this.runPagePromises.delete(key);
      });
      this.runPagePromises.set(key, promise);
    }
    return promise;
  }

  private async fetchRunPage(wf: WorkflowItem, offset: number): Promise<RunPage> {
    if (!wf.repo.cdsRepo) {
      return { runs: [], offset, hasMore: false };
    }
    const { projectKey, vcsName, id: repoId } = wf.repo.cdsRepo;

    // Fetch one extra run to know whether another page exists.
    const runs = await CDS.getWorkflowHistory(
      projectKey,
      vcsName,
      repoId,
      wf.cdsWorkflowName,
      {
        offset,
        limit: RUN_PAGE_SIZE + 1,
      },
    );
    const pageRuns = runs.slice(0, RUN_PAGE_SIZE);

    return {
      runs: pageRuns.map((r) => new RunItem(r, wf)),
      offset: offset + pageRuns.length,
      hasMore: runs.length > RUN_PAGE_SIZE,
    };
  }

  private renderRunNodes(wf: WorkflowItem): TreeNode[] {
    const key = wf.id!;
    const page = this.runPages.get(key);
    if (!page) {
      return [];
    }
    const nodes: TreeNode[] = [];
    if (page.runs.length === 0) {
      nodes.push(new NoRunsItem());
      return nodes;
    }
    nodes.push(...page.runs);
    if (page.hasMore) {
      nodes.push(new LoadMoreItem(wf));
    }
    return nodes;
  }

  private async findCdsDirs(dir: string, depth = 0): Promise<string[]> {
    if (depth > 3) {
      return [];
    }
    const found: string[] = [];
    try {
      const entries = await fsp.readdir(dir, { withFileTypes: true });
      for (const entry of entries) {
        if (!entry.isDirectory()) {
          continue;
        }
        const full = path.join(dir, entry.name);
        if (entry.name === ".cds") {
          found.push(full);
        } else if (
          !entry.name.startsWith(".") &&
          entry.name !== "node_modules"
        ) {
          found.push(...await this.findCdsDirs(full, depth + 1));
        }
      }
    } catch {
      /* skip unreadable dirs */
    }
    return found;
  }

  private async scanYamlFiles(dir: string): Promise<string[]> {
    const results: string[] = [];
    try {
      const entries = await fsp.readdir(dir, { withFileTypes: true });
      for (const entry of entries) {
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) {
          results.push(...await this.scanYamlFiles(full));
        } else if (
          entry.isFile() &&
          !entry.name.startsWith(".") &&
          (entry.name.endsWith(".yaml") || entry.name.endsWith(".yml"))
        ) {
          results.push(full);
        }
      }
    } catch {
      /* skip */
    }
    return results;
  }

  /**
   * Extract the "org/repo" slug from the git remote origin URL.
   * Handles SSH (git@host:org/repo.git) and HTTPS (https://host/org/repo.git).
   * Returns undefined if it cannot be determined.
   */
  private async getGitRemoteSlug(repoRoot: string): Promise<string | undefined> {
    try {
      const gitConfigPath = path.join(repoRoot, ".git", "config");
      const content = await fsp.readFile(gitConfigPath, "utf-8");
      // Find [remote "origin"] section and extract url
      const originMatch = content.match(
        /\[remote\s+"origin"\][^\[]*url\s*=\s*(.+)/m,
      );
      if (!originMatch) { return undefined; }
      const url = originMatch[1].trim();
      // SSH: git@host:org/repo.git or ssh://git@host/org/repo.git
      const sshMatch = url.match(/[:\/]([^/:]+\/[^/]+?)(?:\.git)?\s*$/);
      if (sshMatch) { return sshMatch[1]; }
      // HTTPS: https://host/org/repo.git
      const httpsMatch = url.match(/\/([^/]+\/[^/]+?)(?:\.git)?\s*$/);
      if (httpsMatch) { return httpsMatch[1]; }
    } catch {
      /* .git/config not readable */
    }
    return undefined;
  }

  /**
   * Match a CDS repository against a local directory.
   * Priority: git remote slug (exact match) > basename fallback.
   */
  private matchesRepo(
    cdsRepo: CdsRepository,
    dirName: string,
    remoteSlug: string | undefined,
  ): boolean {
    // If we have a git remote slug, use it for precise matching
    if (remoteSlug) {
      // cdsRepo.repoName is typically "org/repo" — compare with slug
      if (cdsRepo.repoName === remoteSlug) {
        return true;
      }
      // Some VCS store with a different prefix, try suffix match
      if (cdsRepo.repoName.endsWith("/" + remoteSlug.split("/").pop())) {
        // Only match if the org part also aligns
        return cdsRepo.repoName === remoteSlug;
      }
    }
    // Fallback to basename matching (only if no remote slug available)
    if (!remoteSlug) {
      return cdsRepo.repoName === dirName || cdsRepo.repoName.endsWith("/" + dirName);
    }
    return false;
  }
}
