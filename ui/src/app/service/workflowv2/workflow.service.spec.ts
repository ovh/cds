import { V2WorkflowRun, V2WorkflowRunJob, V2WorkflowRunJobStatus, V2WorkflowRunStatus } from "../../../../libs/workflow-graph/src/lib/v2.workflow.run.model";
import { isRunBehind, isRunJobBehind } from "./workflow.service";

describe('isRunJobBehind', () => {
	const job = (status: V2WorkflowRunJobStatus, id = 'run-job-1') => <V2WorkflowRunJob>{ id, status };

	it('drops a job going back to building once it ended', () => {
		expect(isRunJobBehind(job(V2WorkflowRunJobStatus.Success), job(V2WorkflowRunJobStatus.Building))).toBeTrue();
		expect(isRunJobBehind(job(V2WorkflowRunJobStatus.Fail), job(V2WorkflowRunJobStatus.Waiting))).toBeTrue();
		expect(isRunJobBehind(job(V2WorkflowRunJobStatus.Building), job(V2WorkflowRunJobStatus.Scheduling))).toBeTrue();
	});

	it('keeps a job moving forward, or within the same stage', () => {
		expect(isRunJobBehind(job(V2WorkflowRunJobStatus.Building), job(V2WorkflowRunJobStatus.Success))).toBeFalse();
		expect(isRunJobBehind(job(V2WorkflowRunJobStatus.Building), job(V2WorkflowRunJobStatus.Building))).toBeFalse();
		// A hatchery releasing a job puts it back to waiting.
		expect(isRunJobBehind(job(V2WorkflowRunJobStatus.Scheduling), job(V2WorkflowRunJobStatus.Waiting))).toBeFalse();
	});

	it('compares nothing between two run jobs, nor without a held one', () => {
		expect(isRunJobBehind(job(V2WorkflowRunJobStatus.Fail, 'run-job-1'), job(V2WorkflowRunJobStatus.Waiting, 'run-job-2'))).toBeFalse();
		expect(isRunJobBehind(undefined, job(V2WorkflowRunJobStatus.Waiting))).toBeFalse();
	});
});

describe('isRunBehind', () => {
	const run = (status: V2WorkflowRunStatus, run_attempt = 1, id = 'run-1') => <V2WorkflowRun>{ id, status, run_attempt };

	it('drops a run going back to building once it ended', () => {
		expect(isRunBehind(run(V2WorkflowRunStatus.Success), run(V2WorkflowRunStatus.Building))).toBeTrue();
		expect(isRunBehind(run(V2WorkflowRunStatus.Building), run(V2WorkflowRunStatus.Crafting))).toBeTrue();
	});

	it('follows a restart, and drops what is left of the previous attempt', () => {
		expect(isRunBehind(run(V2WorkflowRunStatus.Success, 1), run(V2WorkflowRunStatus.Building, 2))).toBeFalse();
		expect(isRunBehind(run(V2WorkflowRunStatus.Building, 2), run(V2WorkflowRunStatus.Success, 1))).toBeTrue();
	});

	it('compares nothing between two runs', () => {
		expect(isRunBehind(run(V2WorkflowRunStatus.Success, 1, 'run-1'), run(V2WorkflowRunStatus.Building, 1, 'run-2'))).toBeFalse();
	});
});
