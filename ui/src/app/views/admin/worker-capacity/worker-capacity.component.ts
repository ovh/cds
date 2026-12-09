import { ChangeDetectionStrategy, ChangeDetectorRef, Component, inject, OnDestroy, OnInit } from '@angular/core';
import {
    HatcheryCapacityGroup,
    HatcheryCapacityGroupedBy,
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
    caption?: string;
}

/** Segments are only drawn for a group with a maximum of its own. */
export class HatcheryGroupRow {
    name: string;
    value: string;
    status: string;
    over: boolean;
    segments: Array<{ kind: string, percent: number }>;
    parts: Array<{ kind: string, label: string }>;
    size: string;
}

export class HatcheryUsage {
    value: string;
    percent: number;
    caption: string;
}

export class HatcheryCard {
    view: HatcheryCapacityView;
    meters: Array<HatcheryMeter>;
    groupsTitle: string;
    groups: Array<HatcheryGroupRow>;
    declining: string;
    cpu: HatcheryUsage;
    memory: HatcheryUsage;
    verdicts: { [verdict: string]: number };
    /** Running jobs out of memory or undersized so far, the reason to open the list. */
    attention: number;
}

export class HatcheryRegion {
    name: string;
    cards: Array<HatcheryCard>;
    declining: number;
}

export type RunningJobsFilterKey = 'project' | 'workflow' | 'flavor';

/** As the live breakdown of the queue: picking a value narrows the list to it. */
export class RunningJobsStatGroup {
    key: RunningJobsFilterKey;
    label: string;
    rows: Array<{ value: string, label: string, title: string, count: number, width: string, active: boolean }>;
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
    regions: Array<HatcheryRegion> = [];
    refreshSubscription: Subscription;
    /** An id rather than a card, so that the drawer survives the refreshes. */
    jobsHatcheryID: string = null;
    /** The running jobs of the drawer, narrowed by the values picked in their breakdown. */
    jobsRows: Array<JobResourceReport> = [];
    jobsStats: Array<RunningJobsStatGroup> = [];
    jobsFilters: { [key in RunningJobsFilterKey]?: string } = {};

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
            // A stable order: what a hatchery declines changes with every heartbeat.
            this.cards = views.map(v => WorkerCapacityComponent.card(v))
                .sort((a, b) => a.view.hatchery_name.localeCompare(b.view.hatchery_name, undefined, { numeric: true }));
            this.regions = WorkerCapacityComponent.regions(this.cards);
            this.buildJobs();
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
        this.jobsFilters = {};
        this.buildJobs();
        this._cd.markForCheck();
    }

    closeJobs(): void {
        this.jobsHatcheryID = null;
        this._cd.markForCheck();
    }

    toggleJobsFilter(key: RunningJobsFilterKey, value: string): void {
        this.jobsFilters = { ...this.jobsFilters, [key]: this.jobsFilters[key] === value ? undefined : value };
        this.jobsPageIndex = 1;
        this.buildJobs();
        this._cd.markForCheck();
    }

    /** The counts cover every running job of the hatchery, whatever is picked, as the queue does. */
    private buildJobs(): void {
        const jobs = this.jobsCard?.view.jobs ?? [];
        const groups: Array<{ key: RunningJobsFilterKey, label: string, value: (r: JobResourceReport) => string,
            name: (r: JobResourceReport) => string }> = [
            { key: 'project', label: 'Project', value: r => r.project_key, name: r => r.project_key },
            { key: 'workflow', label: 'Workflow', value: r => `${r.project_key}/${r.vcs_server}/${r.repository}/${r.workflow_name}`,
                name: r => r.workflow_name },
            { key: 'flavor', label: 'Flavor', value: r => WorkerCapacityComponent.flavor(r), name: r => JobResourceFormat.flavor(WorkerCapacityComponent.flavor(r)) }
        ];
        this.jobsStats = groups.map(g => {
            const counts = new Map<string, { label: string, count: number }>();
            jobs.forEach(j => {
                const v = g.value(j);
                counts.set(v, { label: g.name(j), count: (counts.get(v)?.count ?? 0) + 1 });
            });
            const max = Array.from(counts.values()).reduce((m, c) => Math.max(m, c.count), 0);
            return {
                key: g.key,
                label: g.label,
                rows: Array.from(counts.entries())
                    .sort((a, b) => b[1].count - a[1].count || a[1].label.localeCompare(b[1].label))
                    .map(([value, c]) => ({
                        value,
                        label: c.label,
                        title: this.jobsFilters[g.key] === value ? 'Show the running jobs of every ' + g.label.toLowerCase() + ' again' :
                            `Show only the running jobs of the ${g.label.toLowerCase()} ${g.key === 'workflow' ? value : c.label}`,
                        count: c.count,
                        width: `${max > 0 ? (c.count / max) * 100 : 0}%`,
                        active: this.jobsFilters[g.key] === value
                    }))
            };
        });
        // A job without a flavor has an empty value, which is a value to narrow on.
        this.jobsRows = jobs.filter(j => groups.every(g => this.jobsFilters[g.key] === undefined || g.value(j) === this.jobsFilters[g.key]));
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

    /** A hatchery reporting no capacity tells no region: they come last. */
    static regions(cards: Array<HatcheryCard>): Array<HatcheryRegion> {
        const regions = new Map<string, HatcheryRegion>();
        cards.forEach(c => {
            const name = c.view.capacity?.region ?? '';
            if (!regions.has(name)) {
                regions.set(name, { name, cards: [], declining: 0 });
            }
            const r = regions.get(name);
            r.cards.push(c);
            if (c.declining) {
                r.declining++;
            }
        });
        return Array.from(regions.values())
            .sort((a, b) => !a.name !== !b.name ? (a.name ? -1 : 1) : a.name.localeCompare(b.name, undefined, { numeric: true }));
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
            if (c.max_containers > 0 || c.containers > 0) {
                meters.push({
                    ...meter(HatcheryLimit.Containers, 'Containers', c.containers, c.max_containers, v => `${v}`),
                    caption: 'Workers, their services, and stopped containers not removed yet'
                });
            }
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

        const byEngine = c?.grouped_by === HatcheryCapacityGroupedBy.Engine;
        const groups = (c?.groups ?? []).map(g => WorkerCapacityComponent.groupRow(g, byEngine ? 'container' : 'VM'))
            .sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));

        return {
            view,
            meters,
            groupsTitle: byEngine ? 'Per docker engine' : 'Per flavor',
            groups,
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
            verdicts,
            attention: (verdicts[JobResourceVerdict.OOM] ?? 0) + (verdicts[JobResourceVerdict.Undersized] ?? 0)
        };
    }

    static groupRow(g: HatcheryCapacityGroup, unit: string): HatcheryGroupRow {
        const counts = g.counts ?? {};
        const kinds = JobResourceFormat.CAPACITY_KINDS.filter(k => counts[k.kind] > 0);
        const total = kinds.reduce((n, k) => n + counts[k.kind], 0);
        const plural = (n: number) => n === 1 ? unit : `${unit}s`;
        const scale = Math.max(g.max ?? 0, total);
        const size = [
            g.vcpu > 0 ? `${g.vcpu} vCPU` : null,
            g.memory > 0 ? JobResourceFormat.bytes(g.memory) : null
        ].filter(v => !!v).join(' · ');
        return {
            name: g.name,
            value: g.max > 0 ? `${total} / ${g.max} ${plural(g.max)}` : `${total} ${plural(total)}`,
            status: !(g.max > 0) ? null : (total > g.max ? 'Over the limit' : (total === g.max ? 'Full' : null)),
            over: g.max > 0 && total > g.max,
            segments: g.max > 0 ? kinds.map(k => ({ kind: k.kind, percent: counts[k.kind] / scale * 100 })) : null,
            parts: kinds.map(k => ({ kind: k.kind, label: `${counts[k.kind]} ${counts[k.kind] === 1 ? k.one : k.many}` })),
            size
        };
    }
}
