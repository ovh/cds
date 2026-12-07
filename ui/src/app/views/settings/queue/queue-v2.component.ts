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
import { QueueService, V2QueueStats } from 'app/service/queue/queue.service';
import { V2WorkflowRunService } from 'app/service/services.module';
import { AutoUnsubscribe } from 'app/shared/decorator/autoUnsubscribe';
import Debounce from 'app/shared/decorator/debounce';
import { ErrorUtils } from 'app/shared/error.utils';
import { Filter } from 'app/shared/input/input-filter.component';
import { ToastService } from 'app/shared/toast/ToastService';
import { EventV2State } from 'app/store/event-v2.state';
import { Store } from '@ngxs/store';
import moment from 'moment';
import { NzMessageService } from 'ng-zorro-antd/message';
import { lastValueFrom, Subscription } from 'rxjs';
import {
    V2Initiator,
    V2WorkflowRunJob,
    V2WorkflowRunJobQueuedStatuses,
    V2WorkflowRunJobStatus
} from '../../../../../libs/workflow-graph/src/lib/v2.workflow.run.model';
import { QueueJobDetail, QueueSearch } from './queue-search';
import { QueueDate, QueuePhase } from './queue-status.component';

@Component({
    standalone: false,
    selector: 'app-queue-v2',
    templateUrl: './queue-v2.html',
    styleUrls: ['./queue-v2.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
@AutoUnsubscribe()
export class QueueV2Component implements OnInit, OnChanges, OnDestroy {
    static readonly PAGE_SIZE = 100;

    /** The statuses of the stats, in the order a job goes through them. */
    readonly statStatuses = ['Blocked', 'Waiting', 'Scheduling', 'Building'];

    /** Scrolls rather than squeezing columns; y only fixes the header, the body fills the column, see job-queue.md §1.1, §1.4. */
    readonly scroll = { x: '1120px', y: '100%' };

    @Input() search: QueueSearch = new QueueSearch();
    @Input() pageIndex: number = 1;
    @Output() searchChange = new EventEmitter<string>();
    @Output() pageIndexChange = new EventEmitter<number>();

    eventSubscription: Subscription;

    loading = true;
    jobs: Array<V2WorkflowRunJob> = [];
    totalCount = 0;
    filters: Array<Filter> = [];
    stats: V2QueueStats = { by_status: [], by_project: [], by_hatchery: [], by_region: [] };
    filterText: string = '';

    private _cd = inject(ChangeDetectorRef);
    private _messageService = inject(NzMessageService);
    private _queueService = inject(QueueService);
    private _store = inject(Store);
    private _toast = inject(ToastService);
    private _workflowService = inject(V2WorkflowRunService);

    ngOnDestroy(): void { } // Should be set to use @AutoUnsubscribe with AOT

    ngOnInit(): void {
        this.eventSubscription = this._store.select(EventV2State.last).subscribe(e => {
            if (!e || e.type.indexOf('RunJob') === -1) {
                return;
            }
            const job = e.payload as V2WorkflowRunJob;
            if (this.matches(job)) {
                this.appendOrUpdateJob(job);
            } else {
                this.removeJob(job.id);
            }
            this._cd.markForCheck();
            this.refreshCount();
        });

        this.loadFilters();
        this.loadStats();
    }

    ngOnChanges(changes: SimpleChanges): void {
        if (changes['search'] || changes['pageIndex']) {
            this.filterText = this.search.text;
            // New reference, so that the OnPush stats block rebuilds its links.
            this.filterToggleParamsFor = (key: string, value: string) => this.filterToggleParams(key, value);
            this.loadJobs();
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
        this.loadStats();
        this.loadFilters();
    }

    async loadJobs() {
        this.loading = true;
        this._cd.markForCheck();

        try {
            const offset = (this.pageIndex - 1) * QueueV2Component.PAGE_SIZE;
            const resp = await lastValueFrom(this._queueService.getV2Jobs(this.params(), offset, QueueV2Component.PAGE_SIZE));
            this.totalCount = parseInt(resp.headers.get('X-Total-Count'), 10) || 0;
            this.jobs = resp.body;
        } catch (e) {
            this._messageService.error(`Unable to list the jobs queue: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
        }

        this.loading = false;
        this._cd.markForCheck();
    }

    async loadFilters() {
        try {
            this.filters = await lastValueFrom(this._queueService.getV2QueueFilters());
        } catch (e) {
            this._messageService.error(`Unable to list the queue filters: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
        }
        this._cd.markForCheck();
    }

    async loadStats() {
        try {
            this.stats = await lastValueFrom(this._queueService.getV2QueueStats());
        } catch (e) {
            this._messageService.error(`Unable to count the queued jobs: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
        }
        this._cd.markForCheck();
    }

    @Debounce(1000)
    async refreshCount() {
        try {
            const resp = await lastValueFrom(this._queueService.getV2Jobs(this.params(), 0, 1));
            this.totalCount = parseInt(resp.headers.get('X-Total-Count'), 10) || 0;
            this._cd.markForCheck();
        } catch (e) { }
        this.loadStats();
    }

    /** Statuses are always sent, so that the API default never applies. */
    params(): { [key: string]: any } {
        return { ...this.search.paramsWithoutStatus(), status: this.statuses() };
    }

    statuses(): Array<string> {
        const statuses = this.search.values('status');
        return statuses.length > 0 ? statuses : [...V2WorkflowRunJobQueuedStatuses];
    }

    /** Arrow function: handed to the stats block as an input. */
    filterToggleParamsFor = (key: string, value: string) => this.filterToggleParams(key, value);

    filterParams(key: string, value: string): { [key: string]: any } {
        return { ...this.search.paramsWith(key, value), page: null };
    }

    filterToggleParams(key: string, value: string): { [key: string]: any } {
        return { ...this.search.paramsToggling(key, value), page: null };
    }

    statusColor(status: string): string {
        return QueueV2Component.statusColor(status);
    }

    static statusColor(status: string): string {
        switch (status) {
            case V2WorkflowRunJobStatus.Blocked: return 'volcano';
            case V2WorkflowRunJobStatus.Waiting: return 'gold';
            case V2WorkflowRunJobStatus.Scheduling: return 'cyan';
            case V2WorkflowRunJobStatus.Building: return 'blue';
            case V2WorkflowRunJobStatus.Retrying: return 'purple';
            default: return 'default';
        }
    }

    async stopJob(job: V2WorkflowRunJob) {
        job.updating = true;
        this._cd.markForCheck();

        try {
            await lastValueFrom(this._workflowService.stopJob(job.project_key, job.workflow_run_id, job.id));
            this._toast.success('', 'Job stopped');
        } catch (e) {
            job.updating = false;
            this._cd.markForCheck();
            this._messageService.error(`Unable to stop the job: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
        }
    }

    // Live updates only apply to the first page, see job-queue.md §5.

    appendOrUpdateJob(job: V2WorkflowRunJob): void {
        if (this.pageIndex > 1) {
            return;
        }
        this.jobs = this.jobs.filter(j => j.id !== job.id).concat(job)
            .sort(QueueV2Component.sortJobs).slice(0, QueueV2Component.PAGE_SIZE);
    }

    removeJob(jobID: string): void {
        this.jobs = this.jobs.filter(j => j.id !== jobID);
    }

    static sortJobs(a: V2WorkflowRunJob, b: V2WorkflowRunJob) {
        return moment(a.queued).isBefore(moment(b.queued)) ? -1 : 1;
    }

    /** Must match the way the API searches, see job-queue.md §5. */
    matches(job: V2WorkflowRunJob): boolean {
        const initiator = this.initiator(job);
        return this.statuses().indexOf(job.status) !== -1 && this.search.matches({
            status: [job.status],
            project: [job.project_key],
            region: [job.region],
            modelType: [job.model_type],
            osArch: [job.model_osarch],
            model: [this.runsOn(job).model],
            hatchery: [job.hatchery_name],
            initiator: [initiator]
        }, [
            job.id,
            job.project_key,
            `${job.vcs_server}/${job.repository}/${job.workflow_name}`,
            `${job.workflow_name}#${job.run_number}`,
            job.job_id,
            job.status,
            job.region,
            job.model_type,
            job.model_osarch,
            this.runsOn(job).model,
            job.hatchery_name,
            job.worker_name,
            initiator,
            job.concurrency?.name,
            JSON.stringify(job.matrix ?? {})
        ]);
    }

    initiator(job: V2WorkflowRunJob): string {
        return V2Initiator.username(job.initiator) || job.username;
    }

    phases(job: V2WorkflowRunJob): Array<QueuePhase> {
        const queued = QueueV2Component.time(job.queued);
        const scheduled = QueueV2Component.time(job.scheduled);
        const started = QueueV2Component.time(job.started);
        const ended = QueueV2Component.time(job.ended);
        const now = Date.now();
        return [
            { key: 'waiting', ms: (scheduled ?? started ?? ended ?? now) - queued },
            { key: 'scheduling', ms: scheduled ? (started ?? ended ?? now) - scheduled : 0 },
            { key: 'building', ms: started ? (ended ?? now) - started : 0 }
        ];
    }

    dates(job: V2WorkflowRunJob): Array<QueueDate> {
        return [
            { label: 'Queued', value: job.queued },
            { label: 'Scheduled', value: job.scheduled },
            { label: 'Started', value: job.started },
            { label: 'Ended', value: job.ended }
        ];
    }

    runsOn(job: V2WorkflowRunJob): { model: string, flavor: string, memory: string } {
        const runsOn = job.job?.['runs-on'];
        if (typeof runsOn === 'string') {
            return { model: job.model || runsOn, flavor: '', memory: '' };
        }
        return {
            model: job.model || runsOn?.model || '',
            flavor: runsOn?.flavor ?? '',
            memory: runsOn?.memory ?? ''
        };
    }

    /** Related values share a line, in a fixed order, keys named after filters, see job-queue.md §1.4. */
    details(job: V2WorkflowRunJob): Array<Array<QueueJobDetail>> {
        const runsOn = this.runsOn(job);
        const concurrency = job.concurrency ? `${job.concurrency.name} (pool of ${job.concurrency.pool})` : '';
        return QueueJobDetail.groups([
            [
                // Displayed by name only, the path is searched on, see job-queue.md §1.4.
                { key: 'model', value: runsOn.model, display: QueueV2Component.shortModel(runsOn.model), filterKey: 'model' },
                { key: 'modelType', value: job.model_type, filterKey: 'modelType' },
                { key: 'osArch', value: job.model_osarch, filterKey: 'osArch' }
            ],
            [
                { key: 'flavor', value: runsOn.flavor },
                { key: 'memory', value: runsOn.memory }
            ],
            [
                { key: 'region', value: job.region, filterKey: 'region' },
                { key: 'hatchery', value: job.hatchery_name, filterKey: 'hatchery' },
                { key: 'worker', value: job.worker_name }
            ],
            [
                { key: 'initiator', value: this.initiator(job), filterKey: 'initiator' },
                { key: 'concurrency', value: concurrency }
            ]
        ]);
    }

    static shortModel(model: string): string {
        const parts = (model ?? '').split('/');
        return parts[parts.length - 1];
    }

    private static time(date: string): number {
        if (!date) {
            return null;
        }
        const time = new Date(date).getTime();
        // A date the job did not reach is either absent or zero, and is not a duration boundary.
        return isNaN(time) || new Date(date).getFullYear() < 2000 ? null : time;
    }
}
