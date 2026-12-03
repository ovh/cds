import { ChangeDetectionStrategy, ChangeDetectorRef, Component, inject, OnDestroy, OnInit } from '@angular/core';
import {
    HatcheryCapacityView,
    HatcheryLimit,
    JobResourceFormat,
    JobResourceReport,
    JobResourceVerdict
} from 'app/model/job-resource.model';
import { JobResourceService } from 'app/service/job-resource/job-resource.service';
import { PathItem } from 'app/shared/breadcrumb/breadcrumb.component';
import { AutoUnsubscribe } from 'app/shared/decorator/autoUnsubscribe';
import { ErrorUtils } from 'app/shared/error.utils';
import { NzMessageService } from 'ng-zorro-antd/message';
import { NzTableSortFn, NzTableSortOrder } from 'ng-zorro-antd/table';
import { interval, lastValueFrom, Subscription } from 'rxjs';

export class HatcheryMeter {
    key: string;
    label: string;
    value: string;
    percent: number;
    unlimited: boolean;
    reached: boolean;
    over: boolean;
}

export class HatcheryUsage {
    value: string;
    percent: number;
    caption: string;
}

export class HatcheryCard {
    view: HatcheryCapacityView;
    meters: Array<HatcheryMeter>;
    declining: string;
    cpu: HatcheryUsage;
    memory: HatcheryUsage;
    verdicts: { [verdict: string]: number };
}

export type RunningJobSortKey = 'project' | 'workflow' | 'job' | 'flavor' | 'cpu' | 'memory' | 'verdict';

/** See job-resource-report.md §5.2. */
@Component({
    standalone: false,
    selector: 'app-worker-capacity',
    templateUrl: './worker-capacity.html',
    styleUrls: ['./worker-capacity.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
@AutoUnsubscribe()
export class WorkerCapacityComponent implements OnInit, OnDestroy {
    static readonly REFRESH_DELAY = 30000;
    static readonly JOBS_PAGE_SIZE = 50;
    static readonly VERDICT_SEVERITY: { [verdict: string]: number } = {
        [JobResourceVerdict.OOM]: 4,
        [JobResourceVerdict.Undersized]: 3,
        [JobResourceVerdict.Oversized]: 2,
        [JobResourceVerdict.Fits]: 1,
        [JobResourceVerdict.Unknown]: 0
    };

    readonly format = JobResourceFormat;

    path: Array<PathItem> = [<PathItem>{ translate: 'common_admin' }, <PathItem>{ text: 'Worker capacity' }];

    loading = false;
    loaded = false;
    cards: Array<HatcheryCard> = [];
    refreshSubscription: Subscription;
    /** An id rather than a card, so that the drawer survives the refreshes. */
    jobsHatcheryID: string = null;

    readonly jobsSortFns: { [key in RunningJobSortKey]: NzTableSortFn<JobResourceReport> } = {
        project: (a, b) => (a.project_key ?? '').localeCompare(b.project_key ?? ''),
        workflow: (a, b) => (a.workflow_name ?? '').localeCompare(b.workflow_name ?? '') || (a.run_number ?? 0) - (b.run_number ?? 0),
        job: (a, b) => (a.job_id ?? '').localeCompare(b.job_id ?? ''),
        flavor: (a, b) => WorkerCapacityComponent.flavor(a).localeCompare(WorkerCapacityComponent.flavor(b)),
        // A job not measured yet sorts below any measure.
        cpu: (a, b) => (a.usage?.cpu_current ?? -1) - (b.usage?.cpu_current ?? -1),
        memory: (a, b) => (a.usage?.memory_current ?? -1) - (b.usage?.memory_current ?? -1),
        verdict: (a, b) => WorkerCapacityComponent.severity(a) - WorkerCapacityComponent.severity(b)
            || (a.usage?.cpu_current ?? -1) - (b.usage?.cpu_current ?? -1)
    };
    readonly jobsSortDirections: Array<NzTableSortOrder> = ['descend', 'ascend'];
    jobsSortKey: RunningJobSortKey = 'verdict';
    jobsSortDescending = true;
    jobsPageIndex = 1;
    jobsPageSize = WorkerCapacityComponent.JOBS_PAGE_SIZE;
    readonly jobsPageSizeOptions = [25, 50, 100, 200];

    private _cd = inject(ChangeDetectorRef);
    private _jobResourceService = inject(JobResourceService);
    private _messageService = inject(NzMessageService);

    ngOnDestroy(): void { } // Should be set to use @AutoUnsubscribe with AOT

    ngOnInit(): void {
        this.load();
        this.refreshSubscription = interval(WorkerCapacityComponent.REFRESH_DELAY).subscribe(() => this.load());
    }

    async load() {
        this.loading = true;
        this._cd.markForCheck();
        try {
            const views = await lastValueFrom(this._jobResourceService.getHatcheriesCapacity()) ?? [];
            this.cards = views.map(v => WorkerCapacityComponent.card(v))
                .sort((a, b) => !!a.declining === !!b.declining ?
                    a.view.hatchery_name.localeCompare(b.view.hatchery_name) : (a.declining ? -1 : 1));
        } catch (e) {
            this._messageService.error(`Unable to get the capacity of the hatcheries: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
        }
        this.loading = false;
        this.loaded = true;
        this._cd.markForCheck();
    }

    get jobsCard(): HatcheryCard {
        return this.cards.find(c => c.view.hatchery_id === this.jobsHatcheryID) ?? null;
    }

    showJobs(card: HatcheryCard): void {
        this.jobsHatcheryID = card.view.hatchery_id;
        this.jobsPageIndex = 1;
        this._cd.markForCheck();
    }

    closeJobs(): void {
        this.jobsHatcheryID = null;
        this._cd.markForCheck();
    }

    jobsSortOrder(key: RunningJobSortKey): NzTableSortOrder {
        if (this.jobsSortKey !== key) {
            return null;
        }
        return this.jobsSortDescending ? 'descend' : 'ascend';
    }

    jobsSortChange(key: RunningJobSortKey, order: NzTableSortOrder): void {
        // Clicking a column resets the others, which report it with a null order.
        if (!order) {
            return;
        }
        this.jobsSortKey = key;
        this.jobsSortDescending = order === 'descend';
    }

    /** The sorters of ng-zorro only answer the mouse: the headers also sort from the keyboard. */
    jobsSortFromKeyboard(key: RunningJobSortKey, event: Event): void {
        event.preventDefault();
        if (this.jobsSortKey === key) {
            this.jobsSortDescending = !this.jobsSortDescending;
        } else {
            this.jobsSortKey = key;
            this.jobsSortDescending = true;
        }
        this._cd.markForCheck();
    }

    jobsAriaSort(key: RunningJobSortKey): string {
        if (this.jobsSortKey !== key) {
            return null;
        }
        return this.jobsSortDescending ? 'descending' : 'ascending';
    }

    memoryAllocated(r: JobResourceReport): number {
        return JobResourceReport.memoryAllocated(r);
    }

    flavorChanged(r: JobResourceReport): boolean {
        const a = r.allocation;
        return !!a?.flavor_requested && !!a?.flavor && a.flavor_requested !== a.flavor;
    }

    trackCard(card: HatcheryCard): string {
        return card.view.hatchery_id;
    }

    static flavor(r: JobResourceReport): string {
        return r.allocation?.flavor || r.allocation?.flavor_requested || r.flavor || '';
    }

    static severity(r: JobResourceReport): number {
        return WorkerCapacityComponent.VERDICT_SEVERITY[r.verdict] ?? 0;
    }

    static card(view: HatcheryCapacityView): HatcheryCard {
        const c = view.capacity;
        const reached = c?.limit_reached ?? [];
        const meters: Array<HatcheryMeter> = [];
        const meter = (key: string, label: string, used: number, max: number, display: (v: number) => string) => ({
            key,
            label,
            value: max > 0 ? `${display(used)} / ${display(max)}` : display(used),
            percent: max > 0 ? JobResourceFormat.boundedPercent(used, max) : null,
            unlimited: !(max > 0),
            reached: reached.indexOf(key) !== -1,
            over: max > 0 && used > max
        });
        if (c) {
            meters.push(meter(HatcheryLimit.Workers, 'Workers', c.workers, c.max_workers, v => `${v}`));
            if (c.max_vcpu > 0 || c.vcpu > 0) {
                meters.push(meter(HatcheryLimit.VCPU, 'vCPU', c.vcpu, c.max_vcpu, v => `${v}`));
            }
            if (c.max_memory > 0 || c.memory > 0) {
                meters.push(meter(HatcheryLimit.Memory, 'Memory', c.memory, c.max_memory, v => JobResourceFormat.bytes(v)));
            }
        }

        const jobs = view.jobs ?? [];
        const measured = jobs.filter(j => !!j.usage);
        const cpuJobs = measured.filter(j => j.allocation?.vcpu > 0);
        const cpuAllocated = cpuJobs.reduce((n, j) => n + j.allocation.vcpu, 0);
        const cpuUsed = cpuJobs.reduce((n, j) => n + (j.usage.cpu_current ?? 0), 0);
        const memoryJobs = measured.filter(j => JobResourceReport.memoryAllocated(j) > 0);
        const memoryAllocated = memoryJobs.reduce((n, j) => n + JobResourceReport.memoryAllocated(j), 0);
        const memoryUsed = memoryJobs.reduce((n, j) => n + (j.usage.memory_current ?? 0), 0);
        const verdicts: { [verdict: string]: number } = {};
        jobs.forEach(j => verdicts[j.verdict || 'unknown'] = (verdicts[j.verdict || 'unknown'] ?? 0) + 1);

        return {
            view,
            meters,
            declining: JobResourceFormat.limitsLabel(reached),
            cpu: cpuAllocated > 0 ? {
                value: `${JobResourceFormat.cores(cpuUsed)} / ${JobResourceFormat.cores(cpuAllocated)}`,
                percent: JobResourceFormat.boundedPercent(cpuUsed, cpuAllocated),
                caption: `${JobResourceFormat.percent(cpuUsed / cpuAllocated)} of the vCPU allocated to the running jobs is used now`
            } : null,
            memory: memoryAllocated > 0 ? {
                value: `${JobResourceFormat.bytes(memoryUsed)} / ${JobResourceFormat.bytes(memoryAllocated)}`,
                percent: JobResourceFormat.boundedPercent(memoryUsed, memoryAllocated),
                caption: `${JobResourceFormat.percent(memoryUsed / memoryAllocated)} of the memory allocated to them is used now`
            } : null,
            verdicts
        };
    }
}
