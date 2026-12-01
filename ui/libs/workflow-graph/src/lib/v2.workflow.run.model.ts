export class V2WorkflowRun {
    id: string;
    project_key: string;
    vcs_server_id: string;
    vcs_server: string;
    repository_id: string;
    repository: string;
    workflow_name: string;
    workflow_sha: string;
    workflow_ref: string;
    status: V2WorkflowRunStatus;
    run_number: number;
    run_attempt: number;
    started: string;
    last_modified: string;
    to_delete: boolean;
    workflow_data: WorkflowRunData;
    user_id: string;
    username: string;
    contexts: any;
    event: WorkflowEvent;
    job_events: V2WorkflowRunJobEvent[];
    annotations: { [key: string]: string };
}

export enum V2WorkflowRunStatus {
    Crafting = "Crafting",
    Building = "Building",
    Blocked = "Blocked",
    Cancelled = "Cancelled",
    Fail = "Fail",
    Stopped = "Stopped",
    Success = "Success",
    Skipped = "Skipped"
}

export function V2WorkflowRunStatusIsTerminated(s: V2WorkflowRunStatus): boolean {
    switch (s) {
        case V2WorkflowRunStatus.Fail:
        case V2WorkflowRunStatus.Stopped:
        case V2WorkflowRunStatus.Success:
        case V2WorkflowRunStatus.Skipped:
            return true;
    }
    return false;
}

export class WorkflowRunData {
    workflow: V2Workflow;
    worker_models: { [key: string]: {} };
    actions: { [key: string]: {} };
}

export class V2WorkflowRunJobEvent {
    user_id: string;
    username: string;
    job_id: string;
    inputs: { [key: string]: any };
    run_attempt: number;
}

export class WorkflowEvent {
    hook_type: string
    ref: string;
    event_name: string;
    sha: string;
    payload: string;
    entity_updated: string;
}

export class V2Workflow {
    name: string;
    repository: WorkflowRepository;
    'commit-status': CommitStatus;
    on: WorkflowOn;
    stages: { [key: string]: V2Stage };
    gates: { [key: string]: V2JobGate };
    jobs: { [key: string]: V2Job };
    env: { [key: string]: string };
    integrations: Array<string>;
    vars: Array<string>;
}

export class WorkflowRepository {
    vcs: string;
    name: string;
}

export class CommitStatus {
    title: string;
    description: string;
}

export class WorkflowOn {
    push: {
        branches: Array<string>;
        tags: Array<string>;
        paths: Array<string>;
    };
    'pull-request': {
        branches: Array<string>;
        comment: string;
        paths: Array<string>;
        types: Array<string>;
    };
    'pull-request-comment': {
        branches: Array<string>;
        comment: string;
        paths: Array<string>;
        types: Array<string>;
    };
    'model-update': {
        models: Array<string>;
        target_branch: string;
    };
    'workflow-update': {
        target_branch: string;
    };
}

export class V2Stage {
    needs: Array<string>;
}

export class V2JobGate {
    if: string;
    inputs: { [key: string]: V2JobGateInput };
    reviewers: V2JobGateReviewers;
}

export class V2JobGateInput {
    type: string;
    default: any;
    values: Array<string>;
    description: string;
    options: V2JobGateOptions;
}

export class V2JobGateOptions {
    values: Array<any>;
    multiple: boolean;
}

export class V2JobGateReviewers {
    groups: string[];
    users: string[];
}

export class V2WorkflowRunJob {
    id: string;
    job_id: string;
    workflow_run_id: string;
    project_key: string;
    vcs_server: string;
    repository: string;
    workflow_name: string;
    run_number: number
    run_attempt: number;
    status: V2WorkflowRunJobStatus;
    queued: string;
    scheduled: string;
    started: string;
    ended: string;
    job: V2Job;
    worker_id: string;
    worker_name: string;
    hatchery_name: string;
    steps_status: { [key: string]: StepStatus };
    /** @deprecated use initiator */
    user_id: string;
    /** @deprecated use initiator */
    username: string;
    initiator: V2Initiator;
    region: string;
    model_type: string;
    model_osarch: string;
    /** Worker model the job asks for, denormalized out of its definition to be filtered on. */
    model: string;
    matrix: { [key: string]: string };
    gate_inputs: { [key: string]: any };
    concurrency: V2RunConcurrency;
    retry: number;

    // UI infos for queue
    updating: boolean;
}

export class V2Initiator {
    user_id: string;
    user: V2InitiatorUser;
    vcs: string;
    vcs_username: string;
    is_admin_with_mfa: boolean;

    /** Name of whoever triggered the run: a CDS user, or a VCS user prefixed by its VCS server. */
    static username(initiator: V2Initiator): string {
        if (!initiator) { return ''; }
        if (initiator.user_id) { return initiator.user?.username ?? ''; }
        if (initiator.vcs && initiator.vcs_username) { return `${initiator.vcs}/${initiator.vcs_username}`; }
        return '';
    }
}

export class V2InitiatorUser {
    username: string;
    email: string;
}

export class V2RunConcurrency {
    name: string;
    scope: string;
    order: string;
    pool: number;
    'cancel-in-progress': boolean;
    if: string;
}

export enum V2WorkflowRunJobStatus {
    Blocked = 'Blocked',
    Cancelled = 'Cancelled',
    Waiting = 'Waiting',
    Building = 'Building',
    Fail = 'Fail',
    Stopped = 'Stopped',
    Success = 'Success',
    Scheduling = 'Scheduling',
    Skipped = 'Skipped',
    Retrying = 'Retrying',
    Unknown = 'Unknown'
}

/** Statuses of a job still occupying the queue, in the order they are gone through. */
export const V2WorkflowRunJobQueuedStatuses = [
    V2WorkflowRunJobStatus.Blocked,
    V2WorkflowRunJobStatus.Waiting,
    V2WorkflowRunJobStatus.Scheduling,
    V2WorkflowRunJobStatus.Building,
    V2WorkflowRunJobStatus.Retrying
];

export function V2WorkflowRunJobStatusIsTerminated(s: V2WorkflowRunJobStatus): boolean {
    switch (s) {
        case V2WorkflowRunJobStatus.Cancelled:
        case V2WorkflowRunJobStatus.Fail:
        case V2WorkflowRunJobStatus.Stopped:
        case V2WorkflowRunJobStatus.Success:
        case V2WorkflowRunJobStatus.Skipped:
            return true;
    }
    return false;
}

export function V2WorkflowRunJobStatusIsActive(s: V2WorkflowRunJobStatus): boolean {
    switch (s) {
        case V2WorkflowRunJobStatus.Unknown:
        case V2WorkflowRunJobStatus.Waiting:
        case V2WorkflowRunJobStatus.Building:
        case V2WorkflowRunJobStatus.Scheduling:
        case V2WorkflowRunJobStatus.Blocked:
            return true;
    }
    return false;
}

export function V2WorkflowRunJobStatusIsFailed(s: V2WorkflowRunJobStatus): boolean {
    switch (s) {
        case V2WorkflowRunJobStatus.Stopped:
        case V2WorkflowRunJobStatus.Fail:
            return true;
    }
    return false;
}

export class V2Job {
    name: string;
    if: string;
    gate: string;
    inputs: { [key: string]: string };
    steps: Array<ActionStep>;
    needs: Array<string>;
    stage: string;
    region: string;
    'continue-on-error': boolean;
    /** Either the worker model name alone, or the model with the flavor and memory it needs. */
    'runs-on': string | V2JobRunsOn;
    strategy: V2JobStrategy;
    integrations: Array<string>;
    vars: Array<string>;
    env: { [key: string]: string };
    services: { [key: string]: any };
}

export class ActionStep {
    id: string;
    uses: string;
    run: string;
    with: { [key: string]: string };
    if: string;
    'continue-on-error': boolean;
    env: { [key: string]: string };
}

export class V2JobStrategy {
    matrix: { [key: string]: Array<string> };
}

export class V2JobRunsOn {
    model: string;
    memory: string;
    flavor: string;
}

export class StepStatus {
    conclusion: string;
    outcome: string;
    outputs: { [key: string]: string };
    started: string;
    ended: string;
}

export class WorkflowRunInfo {
    id: string;
    workflow_run_id: string;
    issued_at: string;
    level: string;
    message: string;
}

export class WorkflowRunResult {
    id: string;
    /** The run job that created the result, which is what puts it on the timeline of that job. */
    workflow_run_job_id: string;
    /** When the result was created. */
    issued_at: string;
    type: WorkflowRunResultType | string;
    detail: WorkflowRunResultDetail;
    metadata: { [key: string]: WorkflowRunResultMetadata };
    url: string;
    label: string;
    identifier: string;
    artifact_manager_metadata: any;
}

export enum WorkflowRunResultMetadataType {
    text = 'TEXT',
    number = 'NUMBER',
    url = 'URL'
}

export class WorkflowRunResultMetadata {
    type: WorkflowRunResultMetadataType
    value: any;
}

export enum WorkflowRunResultType {
    tests = 'tests',
    coverage = "coverage",
	release = "release",
	generic = "generic",
	variable = "variable"
}

export class WorkflowRunResultDetail {
    data: any;
    type: string;
}

export class V2WorkflowRunManualRequest {
    branch: string;
    tag: string;
    sha: string;
    workflow_branch: string;
    workflow_tag: string;
    target_repository: string;
    payload: any;
    job_inputs: { [key: string]: any };
}

export class V2WorkflowRunManualResponse {
    hook_event_uuid: string;
    ui_url: string;
}

export class V2WorkflowRunTriggerJobsRequest {
    job_inputs: { [jobIdentifier: string]: { [inputName: string]: any } };
}

/**
 * Group a set of selected run job IDs by their workflow job definition name (job_id).
 * Returns a map of job_id → set of selected run job IDs for that job.
 */
export function groupRunJobSelectionsByJobId(
    selectedRunJobIds: Array<string>,
    allRunJobs: V2WorkflowRunJob[]
): Map<string, Array<string>> {
    const byJobId = new Map<string, Array<string>>();
    for (const runJobId of selectedRunJobIds) {
        const job = allRunJobs.find(j => j.id === runJobId);
        if (job) {
            if (!byJobId.has(job.job_id)) {
                byJobId.set(job.job_id, []);
            }
            byJobId.get(job.job_id).push(runJobId);
        }
    }
    return byJobId;
}

/**
 * Check whether all run job variants of a workflow job definition are selected.
 * For non-matrix jobs this means the single run job is selected.
 * For matrix jobs this means every variant is selected.
 */
export function areAllJobVariantsSelected(
    jobId: string,
    selectedRunJobIds: Array<string>,
    allRunJobs: V2WorkflowRunJob[]
): boolean {
    const variants = allRunJobs.filter(j => j.job_id === jobId);
    if (variants.length === 0) { return false; }
    return variants.every(j => selectedRunJobIds.includes(j.id));
}