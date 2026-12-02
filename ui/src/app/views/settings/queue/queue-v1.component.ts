import {
    ChangeDetectionStrategy,
    ChangeDetectorRef,
    Component,
    EventEmitter,
    inject,
    Input,
    OnChanges,
    OnDestroy,
    OnInit,
    Output,
    SimpleChanges
} from '@angular/core';
import { Store } from '@ngxs/store';
import { EventType } from 'app/model/event.model';
import { PipelineStatus } from 'app/model/pipeline.model';
import { Requirement } from 'app/model/requirement.model';
import { WorkflowNodeJobRun } from 'app/model/workflow.run.model';
import { QueueService, V2QueueCount, V2QueueStats } from 'app/service/queue/queue.service';
import { WorkflowRunService } from 'app/service/workflow/run/workflow.run.service';
import { AutoUnsubscribe } from 'app/shared/decorator/autoUnsubscribe';
import { ErrorUtils } from 'app/shared/error.utils';
import { Filter } from 'app/shared/input/input-filter.component';
import { ToastService } from 'app/shared/toast/ToastService';
import { EventState } from 'app/store/event.state';
import moment from 'moment';
import { NzMessageService } from 'ng-zorro-antd/message';
import { lastValueFrom, Subscription } from 'rxjs';
import { QueueJobDetail, QueueSearch } from './queue-search';
import { QueueDate, QueuePhase } from './queue-status.component';

@Component({
    standalone: false,
    selector: 'app-queue-v1',
    templateUrl: './queue-v1.html',
    styleUrls: ['./queue-v1.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
@AutoUnsubscribe()
export class QueueV1Component implements OnInit, OnChanges, OnDestroy {
    /** Scrolls rather than squeezing columns; y only fixes the header, the body fills the column, see job-queue.md §1.1, §1.4. */
    readonly scroll = { x: '1140px', y: '100%' };

    static readonly STATUSES = [PipelineStatus.WAITING, PipelineStatus.BUILDING];
    readonly statStatuses: Array<string> = QueueV1Component.STATUSES;

    /** Requirement types add their own keys, see job-queue.md §2.3. */
    static readonly FILTER_KEYS = [
        { key: 'status', example: 'Waiting or Building' },
        { key: 'project', example: 'project key' },
        { key: 'hatchery', example: 'hatchery that took the job' },
        { key: 'model', example: 'worker model of the job' },
        { key: 'triggeredBy', example: 'user that triggered the run' }
    ];

    @Input() search: QueueSearch = new QueueSearch();
    @Output() searchChange = new EventEmitter<string>();

    eventSubscription: Subscription;

    loading = true;
    /** Unsearched: the filter values and the stats are computed from it. */
    allJobs: Array<WorkflowNodeJobRun> = [];
    jobs: Array<WorkflowNodeJobRun> = [];
    filters: Array<Filter> = [];
    filterText: string = '';
    stats: V2QueueStats = { by_status: [], by_project: [], by_hatchery: [] };

    private _cd = inject(ChangeDetectorRef);
    private _messageService = inject(NzMessageService);
    private _queueService = inject(QueueService);
    private _store = inject(Store);
    private _toast = inject(ToastService);
    private _wfRunService = inject(WorkflowRunService);

    ngOnDestroy(): void { } // Should be set to use @AutoUnsubscribe with AOT

    ngOnInit(): void {
        this.eventSubscription = this._store.select(EventState.last).subscribe(e => {
            if (!e || e.type_event !== EventType.RUN_WORKFLOW_JOB) {
                return;
            }
            const jobID = e.payload['id'];
            if (QueueV1Component.STATUSES.indexOf(e.status) === -1) {
                this.removeJob(jobID);
                this._cd.markForCheck();
                return;
            }
            this._queueService.getJobInfos(jobID).subscribe({
                next: job => { this.appendOrUpdateJob(job); this._cd.markForCheck(); },
                error: () => { this.removeJob(jobID); this._cd.markForCheck(); }
            });
        });
    }

    ngOnChanges(changes: SimpleChanges): void {
        if (changes['search']) {
            this.filterText = this.search.text;
            // New reference, so that the OnPush stats block rebuilds its links.
            this.filterToggleParamsFor = (key: string, value: string) => this.search.paramsToggling(key, value);
            if (this.allJobs.length > 0) {
                // The whole queue is already there: searching it again needs no request.
                this.applySearch();
            } else {
                this.loadJobs();
            }
        }
    }

    changeFilter(text: string): void {
        this.filterText = text;
    }

    submitForm(): void {
        this.searchChange.emit(this.filterText);
    }

    /** Runs the search typed in the box, or the current one again, see job-queue.md §2.6. */
    refresh(): void {
        if (this.filterText !== this.search.text) {
            this.submitForm();
            return;
        }
        this.loadJobs();
    }

    /** Every status, whatever the search: filter values and stats describe the whole queue. */
    async loadJobs() {
        this.loading = true;
        this._cd.markForCheck();

        try {
            const resp = await lastValueFrom(this._queueService.getWorkflows(QueueV1Component.STATUSES));
            this.allJobs = resp.map(j => QueueV1Component.mapJob(j)).sort(QueueV1Component.sortJobs);
            this.countStats();
            this.applySearch();
        } catch (e) {
            this._messageService.error(`Unable to list the legacy jobs: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
        }

        this.loading = false;
        this._cd.markForCheck();
    }

    applySearch(): void {
        this.jobs = this.allJobs.filter(j => this.matches(j));
        this.filters = this.computeFilters();
        this._cd.markForCheck();
    }

    countStats(): void {
        this.stats = {
            by_status: this.countBy(j => j.status),
            by_project: this.countBy(j => j.mParameters?.['cds.project']),
            by_hatchery: this.countBy(j => j.hatchery_name)
        };
    }

    countBy(value: (job: WorkflowNodeJobRun) => string): Array<V2QueueCount> {
        const counts: { [value: string]: number } = {};
        this.allJobs.forEach(j => {
            const v = value(j);
            if (v) { counts[v] = (counts[v] ?? 0) + 1; }
        });
        return Object.keys(counts)
            .map(v => <V2QueueCount>{ value: v, count: counts[v] })
            .sort((a, b) => b.count - a.count || a.value.localeCompare(b.value));
    }

    computeFilters(): Array<Filter> {
        const options: { [key: string]: Array<string> } = {};
        const add = (key: string, value: string) => {
            if (!value) { return; }
            if (!options[key]) { options[key] = []; }
            if (options[key].indexOf(value) === -1) { options[key].push(value); }
        };
        const requirementKeys: Array<string> = [];

        this.allJobs.forEach(job => {
            const values = this.filterValues(job);
            Object.keys(values).forEach(key => values[key].forEach(v => add(key, v)));
            this.requirements(job).forEach(r => {
                if (QueueV1Component.FILTER_KEYS.findIndex(f => f.key === r.type) !== -1) { return; }
                if (requirementKeys.indexOf(r.type) === -1) { requirementKeys.push(r.type); }
                add(r.type, r.value);
            });
        });

        const filters = QueueV1Component.FILTER_KEYS.map(f => <Filter>{
            key: f.key,
            example: f.example,
            options: f.key === 'status' ? [...QueueV1Component.STATUSES] : (options[f.key] ?? []).sort()
        });
        return filters.concat(requirementKeys.sort().map(type => <Filter>{
            key: type,
            example: 'job requirement',
            options: (options[type] ?? []).sort()
        }));
    }

    /** Arrow function: handed to the stats block as an input. */
    filterToggleParamsFor = (key: string, value: string) => this.search.paramsToggling(key, value);

    filterParams(key: string, value: string): { [key: string]: any } {
        return this.search.paramsWith(key, value);
    }

    statusColor(status: string): string {
        return QueueV1Component.statusColor(status);
    }

    static statusColor(status: string): string {
        switch (status) {
            case PipelineStatus.WAITING: return 'gold';
            case PipelineStatus.BUILDING: return 'blue';
            default: return 'default';
        }
    }

    async stopJob(job: WorkflowNodeJobRun) {
        job.updating = true;
        this._cd.markForCheck();

        try {
            await lastValueFrom(this._wfRunService.stopNodeRun(job.mParameters['cds.project'], job.mParameters['cds.workflow'],
                parseInt(job.mParameters['cds.run.number'], 10), parseInt(job.mParameters['cds.node.id'], 10)
            ));
            this._toast.success('', 'Job stopped');
        } catch (e) {
            job.updating = false;
            this._cd.markForCheck();
            this._messageService.error(`Unable to stop the node run: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
        }
    }

    appendOrUpdateJob(job: WorkflowNodeJobRun): void {
        this.allJobs = this.allJobs.filter(j => j.id !== job.id)
            .concat(QueueV1Component.mapJob(job)).sort(QueueV1Component.sortJobs);
        this.countStats();
        this.applySearch();
    }

    removeJob(jobID: number): void {
        if (!this.allJobs.some(j => j.id === jobID)) {
            return;
        }
        this.allJobs = this.allJobs.filter(j => j.id !== jobID);
        this.countStats();
        this.applySearch();
    }

    static mapJob(job: WorkflowNodeJobRun): WorkflowNodeJobRun {
        return {
            ...job,
            mParameters: (job.parameters ?? []).reduce((params, param) => {
                params[param.name] = param.value;
                return params;
            }, {})
        };
    }

    static sortJobs(a: WorkflowNodeJobRun, b: WorkflowNodeJobRun) {
        return moment(a.queued).isBefore(moment(b.queued)) ? -1 : 1;
    }

    filterValues(job: WorkflowNodeJobRun): { [key: string]: Array<string> } {
        const values: { [key: string]: Array<string> } = {
            status: [job.status],
            project: [job.mParameters?.['cds.project']],
            hatchery: [job.hatchery_name],
            model: [job.model],
            triggeredBy: [job.mParameters?.['cds.triggered_by'], job.mParameters?.['cds.triggered_by.username']]
        };
        this.requirements(job).forEach(r => {
            if (!values[r.type]) { values[r.type] = []; }
            values[r.type].push(r.value);
        });
        return values;
    }

    matches(job: WorkflowNodeJobRun): boolean {
        return this.search.matches(this.filterValues(job), [
            job.mParameters?.['cds.project'],
            job.mParameters?.['cds.workflow'],
            `${job.mParameters?.['cds.workflow']}#${job.mParameters?.['cds.run.number']}`,
            job.mParameters?.['cds.node'],
            job.mParameters?.['cds.job'],
            job.status,
            job.hatchery_name,
            job.job?.worker_name,
            job.model,
            job.mParameters?.['cds.triggered_by'],
            job.mParameters?.['cds.triggered_by.username'],
            this.requirements(job).map(r => `${r.type}: ${r.value}`).join(' ')
        ]);
    }

    requirements(job: WorkflowNodeJobRun): Array<Requirement> {
        return job.job?.action?.requirements ?? [];
    }

    phases(job: WorkflowNodeJobRun): Array<QueuePhase> {
        const queued = QueueV1Component.time(job.queued);
        const start = QueueV1Component.time(job.start);
        const done = QueueV1Component.time(job.done);
        const now = Date.now();
        return [
            { key: 'waiting', ms: (start ?? done ?? now) - queued },
            { key: 'building', ms: start ? (done ?? now) - start : 0 }
        ];
    }

    dates(job: WorkflowNodeJobRun): Array<QueueDate> {
        return [
            { label: 'Queued', value: job.queued },
            { label: 'Started', value: job.start },
            { label: 'Done', value: job.done }
        ];
    }

    /** Related values share a line, in a fixed order, keys named after filters, see job-queue.md §1.4. */
    details(job: WorkflowNodeJobRun): Array<Array<QueueJobDetail>> {
        // Sorted, as each job declares its requirements in its own order.
        const requirements = this.requirements(job)
            .map(r => <QueueJobDetail>{ key: r.type, value: r.value, filterKey: r.type })
            .sort((a, b) => a.key.localeCompare(b.key) || a.value.localeCompare(b.value));

        return QueueJobDetail.groups([
            [{ key: 'model', value: job.model, filterKey: 'model' }],
            [
                { key: 'hatchery', value: job.hatchery_name, filterKey: 'hatchery' },
                { key: 'worker', value: job.job?.worker_name },
                { key: 'bookedBy', value: job.bookedby?.name }
            ],
            [{
                key: 'triggeredBy',
                value: job.mParameters?.['cds.triggered_by'] || job.mParameters?.['cds.triggered_by.username'],
                filterKey: 'triggeredBy'
            }],
            requirements
        ]);
    }

    private static time(date: string): number {
        if (!date) {
            return null;
        }
        const parsed = new Date(date);
        // A date the job did not reach is either absent or zero, and is not a duration boundary.
        return isNaN(parsed.getTime()) || parsed.getFullYear() < 2000 ? null : parsed.getTime();
    }
}
