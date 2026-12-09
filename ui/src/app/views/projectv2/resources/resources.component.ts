import { HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectionStrategy, ChangeDetectorRef, Component, inject, OnDestroy, OnInit } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';
import { Store } from '@ngxs/store';
import {
    JobResourceAggregate,
    JobResourceFormat,
    JobResourceListLimit,
    JobResourcePeriods,
    JobResourceProjectReport,
    JobResourceWaste
} from 'app/model/job-resource.model';
import { Project } from 'app/model/project.model';
import { JobResourceService } from 'app/service/job-resource/job-resource.service';
import { AutoUnsubscribe } from 'app/shared/decorator/autoUnsubscribe';
import { ErrorUtils } from 'app/shared/error.utils';
import { ResourceSortKey, ResourceTotals } from 'app/shared/resource-viz/resource-totals';
import { WasteBarRow, WasteBarsComponent } from 'app/shared/resource-viz/waste-bars.component';
import { AuthenticationState } from 'app/store/authentication.state';
import { ProjectV2State } from 'app/store/project-v2.state';
import { NzMessageService } from 'ng-zorro-antd/message';
import { NzTableSortOrder } from 'ng-zorro-antd/table';
import { lastValueFrom, Subscription } from 'rxjs';

export type ResourceView = 'size' | 'hours';

export class ResourceFlavorRow {
    flavor: string;
    totals: ResourceTotals;
    /** Of the last run. */
    verdict: string;
}

export class ResourceJobGroup {
    jobID: string;
    totals: ResourceTotals;
    flavors: Array<ResourceFlavorRow>;
}

export class ResourceWorkflowGroup {
    key: string;
    vcsServer: string;
    repository: string;
    name: string;
    totals: ResourceTotals;
    jobs: Array<ResourceJobGroup>;
    rows: number;
}

/** See job-resource-report.md §5.4. */
@Component({
    standalone: false,
    selector: 'app-projectv2-resources',
    templateUrl: './resources.html',
    styleUrls: ['./resources.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
@AutoUnsubscribe()
export class ProjectV2ResourcesComponent implements OnInit, OnDestroy {
    static readonly DEFAULT_PERIOD = '7d';

    readonly periods = JobResourcePeriods;
    readonly listLimit = JobResourceListLimit;
    readonly format = JobResourceFormat;
    readonly periodOptions = this.periods.map(p => ({ label: p.label, value: p.key }));
    readonly wasteOptions = [{ label: 'CPU', value: 'cpu' }, { label: 'Memory', value: 'memory' }];
    readonly viewOptions = [{ label: 'Size', value: 'size' }, { label: 'Hours', value: 'hours' }];
    readonly wasteTexts = WasteBarsComponent.TEXTS;
    /** The default order, on the CPU left unused, is kept by both views. */
    readonly viewSortKeys: { [view in ResourceView]: Array<ResourceSortKey> } = {
        size: ['runs', 'cpuUsed', 'cpuRequested', 'memoryUsed', 'memoryRequested', 'oom', 'wasted'],
        hours: ['runs', 'building', 'used', 'allocated', 'memoryReached', 'memoryAllocated', 'oom', 'wasted']
    };
    readonly sortDirections: Array<NzTableSortOrder> = ['descend', 'ascend'];

    project: Project;
    queryParamsSubscription: Subscription;

    loading = false;
    forbidden = false;
    aggregates: Array<JobResourceAggregate> = [];
    /** Every workflow path and flavor of the period, listed or not. */
    periodWorkflows: Array<string> = [];
    periodFlavors: Array<string> = [];
    groups: Array<ResourceWorkflowGroup> = [];
    /** Valued by workflow path, see JobResourceFormat.workflowPath. */
    workflowOptions: Array<{ value: string, label: string }> = [];
    flavorOptions: Array<string> = [];

    summary = new ResourceTotals();
    wasteRows: Array<WasteBarRow> = [];
    rowCount = 0;
    /** Job and flavor pairs of the period left out of the list. */
    hidden = 0;
    /** Job and flavor pairs worth listing that the limit of the list left out. */
    truncated = 0;

    period = ProjectV2ResourcesComponent.DEFAULT_PERIOD;
    workflow: string = null;
    flavor: string = null;
    showAll = false;
    waste: JobResourceWaste = 'cpu';
    view: ResourceView = 'size';
    sortKey: ResourceSortKey = 'wasted';
    sortDescending = true;

    /** The period and listing the filter options were read on: a filter keeps the others offered. */
    private optionsScope: string;
    /** The filters the report was loaded with: switching the waste drawn needs no new one. */
    private loadScope: string;
    /** The filters of the figures shown, which a failed refresh of the same filters keeps. */
    private shownScope: string;
    private request = 0;

    get columnCount(): number {
        return this.view === 'size' ? 10 : 11;
    }

    /** What the list holds, laid out by the title's info tip and read as a whole to screen readers. */
    get listTexts(): { listed: string, row: string, order: string } {
        return {
            listed: this.showAll ? 'Every job of the period, whatever the verdicts of its runs' :
                'The jobs whose last run was out of memory, undersized or oversized',
            row: `Every run of a job on a flavor over the last ${this.periodLabel}, added up: not its last run`,
            order: `Grouped by workflow${this.sortKey === 'wasted' ? ', the most reserved CPU left unused first' : ''}`
        };
    }

    get rowsHint(): string {
        const t = this.listTexts;
        return `${t.row}. ${t.order}.`;
    }

    get listTip(): string {
        return `${this.listTexts.listed}. ${this.rowsHint}`;
    }

    get periodLabel(): string {
        return this.periods.find(p => p.key === this.period)?.label;
    }

    private _activatedRoute = inject(ActivatedRoute);
    private _cd = inject(ChangeDetectorRef);
    private _jobResourceService = inject(JobResourceService);
    private _messageService = inject(NzMessageService);
    private _router = inject(Router);
    private _store = inject(Store);

    readonly isAdmin = !!this._store.selectSnapshot(AuthenticationState.summary)?.isAdmin();
    recomputing = false;

    constructor() {
        this.project = this._store.selectSnapshot(ProjectV2State.current);
    }

    ngOnDestroy(): void { } // Should be set to use @AutoUnsubscribe with AOT

    ngOnInit(): void {
        this.queryParamsSubscription = this._activatedRoute.queryParams.subscribe(values => {
            this.period = this.periods.find(p => p.key === values['period'])?.key ?? ProjectV2ResourcesComponent.DEFAULT_PERIOD;
            this.workflow = values['workflow'] || null;
            this.flavor = values['flavor'] || null;
            this.showAll = values['all'] === 'true';
            this.waste = values['waste'] === 'memory' ? 'memory' : 'cpu';
            this.view = values['view'] === 'hours' ? 'hours' : 'size';
            if (this.viewSortKeys[this.view].indexOf(this.sortKey) === -1) {
                this.sortKey = 'wasted';
                this.sortDescending = true;
            }
            const scope = JSON.stringify([this.period, this.workflow, this.flavor, this.showAll]);
            if (scope === this.loadScope) {
                this.build();
                return;
            }
            this.loadScope = scope;
            this.load();
        });
    }

    async load() {
        const request = ++this.request;
        this.loading = true;
        this._cd.markForCheck();
        const period = this.periods.find(p => p.key === this.period);
        const until = new Date();
        const since = new Date(until.getTime() - period.hours * 3600 * 1000);
        const scope = this.loadScope;
        let report: JobResourceProjectReport = null;
        let failed = false;
        try {
            report = await lastValueFrom(this._jobResourceService.getProjectReport(this.project.key, since, until,
                this.workflow, this.flavor, this.showAll));
        } catch (e) {
            if (request === this.request) {
                if (e instanceof HttpErrorResponse && e.status === 403) {
                    this.forbidden = true;
                } else {
                    failed = true;
                    this._messageService.error(`Unable to get the resources of the project: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
                }
            }
        }
        // A response to filters changed since is dropped.
        if (request !== this.request) {
            return;
        }
        if (failed && scope === this.shownScope) {
            this.loading = false;
            this._cd.markForCheck();
            return;
        }
        this.shownScope = scope;
        this.aggregates = report?.jobs ?? [];
        this.periodWorkflows = report?.workflows ?? [];
        this.periodFlavors = report?.flavors ?? [];
        this.summary = ResourceTotals.fromSummary(report?.summary);
        this.hidden = report?.hidden ?? 0;
        this.truncated = report?.truncated ?? 0;
        this.buildOptions();
        this.loading = false;
        this.build();
    }

    refresh(): void {
        this.load();
    }

    async recomputeVerdicts() {
        this.recomputing = true;
        this._cd.markForCheck();
        try {
            await lastValueFrom(this._jobResourceService.recomputeVerdicts(this.project.key));
            this._messageService.success('The verdicts of the project are being computed again: refresh in a few minutes', { nzDuration: 5000 });
        } catch (e) {
            this._messageService.error(`Unable to compute the verdicts again: ${ErrorUtils.print(e)}`, { nzDuration: 5000 });
        }
        this.recomputing = false;
        this._cd.markForCheck();
    }

    changePeriod(period: string): void {
        this.navigate({ period: period === ProjectV2ResourcesComponent.DEFAULT_PERIOD ? null : period });
    }

    changeWorkflow(workflow: string): void {
        this.navigate({ workflow: workflow || null });
    }

    changeFlavor(flavor: string): void {
        this.navigate({ flavor: flavor || null });
    }

    changeShowAll(all: boolean): void {
        this.navigate({ all: all ? 'true' : null });
    }

    changeWaste(waste: JobResourceWaste): void {
        this.navigate({ waste: waste === 'memory' ? 'memory' : null });
    }

    changeView(view: ResourceView): void {
        this.navigate({ view: view === 'hours' ? 'hours' : null });
    }

    sortOrder(key: ResourceSortKey): NzTableSortOrder {
        if (this.sortKey !== key) {
            return null;
        }
        return this.sortDescending ? 'descend' : 'ascend';
    }

    /** Sorted here: the sort of the table would break the grouping by workflow and job. */
    sortChange(key: ResourceSortKey, order: NzTableSortOrder): void {
        // Clicking a column resets the others, which report it with a null order.
        if (!order) {
            return;
        }
        this.sortKey = key;
        this.sortDescending = order === 'descend';
        this.build();
    }

    /** The sorters of ng-zorro only answer the mouse: the headers also sort from the keyboard. */
    sortFromKeyboard(key: ResourceSortKey, event: Event): void {
        event.preventDefault();
        if (this.sortKey === key) {
            this.sortDescending = !this.sortDescending;
        } else {
            this.sortKey = key;
            this.sortDescending = true;
        }
        this.build();
    }

    ariaSort(key: ResourceSortKey): string {
        if (this.sortKey !== key) {
            return null;
        }
        return this.sortDescending ? 'descending' : 'ascending';
    }

    private workflowLabel(path: string): string {
        return this.workflowOptions.find(o => o.value === path)?.label ?? JobResourceFormat.workflowOptions([path])[0].label;
    }

    private navigate(queryParams: { [key: string]: any }): void {
        this._router.navigate([], { relativeTo: this._activatedRoute, queryParams, queryParamsHandling: 'merge' });
    }

    /** A filter in effect keeps its options, so that picking a workflow does not leave only that one. */
    private buildOptions(): void {
        const scope = this.period;
        const scopeChanged = this.optionsScope !== scope;
        this.optionsScope = scope;
        const options = (current: Array<string>, values: Array<string>, selected: string): Array<string> => {
            const next = !selected || scopeChanged ? values : current;
            return Array.from(new Set([...next, ...(selected ? [selected] : [])])).sort();
        };
        this.workflowOptions = JobResourceFormat.workflowOptions(options(this.workflowOptions.map(o => o.value),
            this.periodWorkflows, this.workflow));
        this.flavorOptions = options(this.flavorOptions, this.periodFlavors, this.flavor);
    }

    private build(): void {
        this.wasteRows = this.aggregates.map(a => {
            const path = JobResourceFormat.workflowPath(a);
            const label = this.workflowLabel(path);
            return {
                ...WasteBarRow.fromAggregate(a, label, this.waste),
                link: [],
                queryParams: { workflow: path },
                linkTitle: `Show only the workflow ${label}`
            };
        });
        this.rowCount = this.aggregates.length;
        this.groups = ProjectV2ResourcesComponent.group(this.aggregates, this.sortKey, this.sortDescending);
        this._cd.markForCheck();
    }

    static group(aggregates: Array<JobResourceAggregate>, key: ResourceSortKey, descending: boolean): Array<ResourceWorkflowGroup> {
        const workflows = new Map<string, ResourceWorkflowGroup>();
        aggregates.forEach(a => {
            const wKey = JobResourceFormat.workflowPath(a);
            if (!workflows.has(wKey)) {
                workflows.set(wKey, {
                    key: wKey,
                    vcsServer: a.vcs_server,
                    repository: a.repository,
                    name: a.workflow_name,
                    totals: new ResourceTotals(),
                    jobs: [],
                    rows: 0
                });
            }
            const w = workflows.get(wKey);
            w.totals.add(a);
            let job = w.jobs.find(j => j.jobID === a.job_id);
            if (!job) {
                job = { jobID: a.job_id, totals: new ResourceTotals(), flavors: [] };
                w.jobs.push(job);
            }
            job.totals.add(a);
            const totals = new ResourceTotals().add(a);
            job.flavors.push({
                flavor: a.flavor,
                totals,
                verdict: a.verdict
            });
        });

        const compare = (x: ResourceTotals, y: ResourceTotals): number => {
            const a = x.value(key);
            const b = y.value(key);
            // Values that cannot be computed always come last, whatever the direction.
            if (a === null && b === null) { return 0; }
            if (a === null) { return 1; }
            if (b === null) { return -1; }
            return descending ? b - a : a - b;
        };

        const groups = Array.from(workflows.values());
        groups.forEach(w => {
            w.jobs.forEach(j => j.flavors.sort((x, y) => compare(x.totals, y.totals)));
            w.jobs.sort((x, y) => compare(x.totals, y.totals));
            w.rows = w.jobs.reduce((n, j) => n + j.flavors.length, 0);
        });
        return groups.sort((x, y) => compare(x.totals, y.totals));
    }
}
