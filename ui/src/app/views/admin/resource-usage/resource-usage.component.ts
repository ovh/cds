import { HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectionStrategy, ChangeDetectorRef, Component, inject, OnDestroy, OnInit } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';
import { Store } from '@ngxs/store';
import { JobResourceAggregate, JobResourceFormat, JobResourcePeriods, JobResourceProjectReport, JobResourceVerdict, JobResourceWaste } from 'app/model/job-resource.model';
import { JobResourceService } from 'app/service/job-resource/job-resource.service';
import { PathItem } from 'app/shared/breadcrumb/breadcrumb.component';
import { AutoUnsubscribe } from 'app/shared/decorator/autoUnsubscribe';
import { ErrorUtils } from 'app/shared/error.utils';
import { ResourceTotals } from 'app/shared/resource-viz/resource-totals';
import { WasteBarsComponent, WasteBarTexts } from 'app/shared/resource-viz/waste-bars.component';
import { AuthenticationState } from 'app/store/authentication.state';
import { NzMessageService } from 'ng-zorro-antd/message';
import { lastValueFrom, Subscription } from 'rxjs';

export class ResourceUsageRow {
    key: string;
    rank: number;
    aggregate: JobResourceAggregate;
    /** Core-seconds or byte-seconds, as the waste ranked on. */
    reserved: number;
    wasted: number;
    /** Share of the largest waste of the ranking, in percent. */
    width: number;
    queryParams: { [key: string]: any };
    projectQueryParams: { [key: string]: any };
}

/** Core-seconds or byte-seconds, as the resource picked; widths against the largest reservation. */
export class ResourceUsageProjectRow {
    key: string;
    rank: number;
    runs: number;
    reserved: number;
    used: number;
    usedWidth: number;
    unusedWidth: number;
    usedShare: string;
    queryParams: { [key: string]: any };
}

export class ResourceUsageOOMRow {
    key: string;
    rank: number;
    aggregate: JobResourceAggregate;
    /** Share of the most kills of the ranking, in percent. */
    width: number;
    runsKilled: number;
    queryParams: { [key: string]: any };
    projectQueryParams: { [key: string]: any };
}

/** See job-resource-report.md §3.1 and §5.6. */
@Component({
    standalone: false,
    selector: 'app-resource-usage',
    templateUrl: './resource-usage.html',
    styleUrls: ['./resource-usage.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
@AutoUnsubscribe()
export class ResourceUsageComponent implements OnInit, OnDestroy {
    static readonly DEFAULT_PERIOD = '7d';

    readonly periods = JobResourcePeriods;
    readonly periodOptions = JobResourcePeriods.map(p => ({ label: p.label, value: p.key }));
    readonly wasteOptions = [{ label: 'CPU', value: 'cpu' }, { label: 'Memory', value: 'memory' }];
    readonly format = JobResourceFormat;
    readonly pageSize = 25;
    readonly limit = 100;

    path: Array<PathItem> = [<PathItem>{ translate: 'common_admin' }, <PathItem>{ text: 'Resource usage' }];

    queryParamsSubscription: Subscription;
    loading = false;
    loaded = false;
    error: string = null;
    rows: Array<ResourceUsageRow> = [];
    projectRows: Array<ResourceUsageProjectRow> = [];
    oomRows: Array<ResourceUsageOOMRow> = [];
    /** Out of memory kills of the jobs of `oomRows`. */
    oomRanked = 0;
    /** Every job of the period, ranked or not. */
    summary = new ResourceTotals();
    /** Job and flavor pairs of the period beyond the limit of the ranking. */
    truncated = 0;
    period = ResourceUsageComponent.DEFAULT_PERIOD;
    waste: JobResourceWaste = 'cpu';
    /** Lags behind `waste` until its ranking is loaded. */
    rowsWaste: JobResourceWaste = 'cpu';
    /** Lags behind `period` until its ranking is loaded. */
    rowsPeriod = ResourceUsageComponent.DEFAULT_PERIOD;
    private request = 0;

    private _activatedRoute = inject(ActivatedRoute);
    private _cd = inject(ChangeDetectorRef);
    private _jobResourceService = inject(JobResourceService);
    private _messageService = inject(NzMessageService);
    private _router = inject(Router);
    private _store = inject(Store);

    readonly isAdmin = !!this._store.selectSnapshot(AuthenticationState.summary)?.isAdmin();
    recomputing = false;

    get texts(): WasteBarTexts {
        return WasteBarsComponent.TEXTS[this.rowsWaste];
    }

    get periodLabel(): string {
        return this.periods.find(p => p.key === this.rowsPeriod)?.label;
    }

    /** What the ranking holds, laid out by the title's info tip and read as a whole to screen readers. */
    get rankingTexts(): { listed: string, row: string, link: string } {
        return {
            listed: `Every finished job of every project over the last ${this.periodLabel}, whatever its verdict, `
                + (this.rowsWaste === 'memory' ? 'the most reserved memory never reached first' : 'the most reserved CPU left unused first'),
            row: 'Every run of a job on a flavor, added up: not its last run',
            link: 'A project leads to its Resources page; a workflow, to that page narrowed to it, with all its jobs'
        };
    }

    get projectsTip(): string {
        return `The projects whose finished jobs reserved the most ${this.rowsWaste === 'memory' ? 'memory' : 'CPU'} over the last ${this.periodLabel}, `
            + 'split into what they used and what they never did. A project leads to its Resources page.';
    }

    get oomTip(): string {
        return `The jobs with the most processes killed for memory over the last ${this.periodLabel}, every run of a job on a flavor added up. `
            + 'The last verdict is the one of its last run: a job already given more memory no longer reads out of memory.';
    }

    get rankingTip(): string {
        const t = this.rankingTexts;
        return `${t.listed}. ${t.row}. ${t.link}.`;
    }

    ngOnDestroy(): void { } // Should be set to use @AutoUnsubscribe with AOT

    async recomputeVerdicts() {
        this.recomputing = true;
        this._cd.markForCheck();
        try {
            await lastValueFrom(this._jobResourceService.recomputeVerdicts());
            this._messageService.success('The verdicts of every project are being computed again: refresh in a few minutes', { nzDuration: 5000 });
        } catch (e) {
            this._messageService.error(`Unable to compute the verdicts again: ${ErrorUtils.print(e)}`, { nzDuration: 5000 });
        }
        this.recomputing = false;
        this._cd.markForCheck();
    }

    ngOnInit(): void {
        this.queryParamsSubscription = this._activatedRoute.queryParams.subscribe(values => {
            this.period = this.periods.find(p => p.key === values['period'])?.key ?? ResourceUsageComponent.DEFAULT_PERIOD;
            this.waste = values['waste'] === 'memory' ? 'memory' : 'cpu';
            this.load();
        });
    }

    changePeriod(period: string): void {
        this.navigate({ period: period === ResourceUsageComponent.DEFAULT_PERIOD ? null : period });
    }

    changeWaste(waste: JobResourceWaste): void {
        this.navigate({ waste: waste === 'memory' ? 'memory' : null });
    }

    async load() {
        const request = ++this.request;
        const waste = this.waste;
        const period = this.period;
        this.loading = true;
        this._cd.markForCheck();
        const hours = this.periods.find(p => p.key === period).hours;
        const until = new Date();
        const since = new Date(until.getTime() - hours * 3600 * 1000);
        let report: JobResourceProjectReport = null;
        let error: string = null;
        try {
            report = await lastValueFrom(this._jobResourceService.getRanking(since, until, this.limit, waste));
        } catch (e) {
            error = e instanceof HttpErrorResponse && e.status === 403 ?
                'The ranking across projects is only shown to administrators, maintainers and hatchery managers.' :
                `Unable to get the ranking across projects: ${ErrorUtils.print(e)}`;
        }
        // A response to a period or a waste changed since is dropped.
        if (request !== this.request) {
            return;
        }
        this.rows = ResourceUsageComponent.rows(report?.jobs ?? [], period, waste);
        this.projectRows = ResourceUsageComponent.projectRows(report?.projects ?? [], period, waste);
        this.oomRows = ResourceUsageComponent.oomRows(report?.oom_jobs ?? [], period);
        this.oomRanked = this.oomRows.reduce((sum, r) => sum + r.aggregate.oom_kills, 0);
        this.summary = ResourceTotals.fromSummary(report?.summary);
        this.truncated = report?.truncated ?? 0;
        this.rowsWaste = waste;
        this.rowsPeriod = period;
        this.error = error;
        this.loaded = true;
        this.loading = false;
        this._cd.markForCheck();
    }

    static rows(ranking: Array<JobResourceAggregate>, period: string, waste: JobResourceWaste): Array<ResourceUsageRow> {
        const rows = ranking.map((a, i) => {
            const reserved = (waste === 'memory' ? a.memory_seconds_allocated : a.core_seconds_allocated) ?? 0;
            const wasted = (waste === 'memory' ? a.memory_seconds_unused : a.core_seconds_unused) ?? 0;
            return {
                key: `${a.project_key}/${JobResourceFormat.workflowPath(a)}/${a.job_id}/${a.flavor}`,
                rank: i + 1,
                aggregate: a,
                reserved,
                wasted,
                width: 0,
                queryParams: {
                    workflow: JobResourceFormat.workflowPath(a),
                    // The job may have no finding: listing every job keeps it in the page.
                    all: 'true',
                    period: period === ResourceUsageComponent.DEFAULT_PERIOD ? null : period,
                    waste: waste === 'memory' ? 'memory' : null
                },
                projectQueryParams: {
                    period: period === ResourceUsageComponent.DEFAULT_PERIOD ? null : period,
                    waste: waste === 'memory' ? 'memory' : null
                }
            };
        });
        const max = rows.reduce((m, r) => Math.max(m, r.wasted), 0);
        rows.forEach(r => r.width = JobResourceFormat.boundedPercent(r.wasted, max));
        return rows;
    }

    static projectRows(projects: Array<JobResourceAggregate>, period: string, waste: JobResourceWaste): Array<ResourceUsageProjectRow> {
        const max = projects.reduce((m, p) => Math.max(m, (waste === 'memory' ? p.memory_seconds_allocated : p.core_seconds_allocated) ?? 0), 0);
        return projects.map((p, i) => {
            const reserved = (waste === 'memory' ? p.memory_seconds_allocated : p.core_seconds_allocated) ?? 0;
            const used = Math.max(0, reserved - ((waste === 'memory' ? p.memory_seconds_unused : p.core_seconds_unused) ?? 0));
            return {
                key: p.project_key,
                rank: i + 1,
                runs: p.runs,
                reserved,
                used,
                usedWidth: JobResourceFormat.boundedPercent(used, max),
                unusedWidth: JobResourceFormat.boundedPercent(reserved - used, max),
                usedShare: JobResourceFormat.percent(reserved > 0 ? used / reserved : null),
                queryParams: {
                    period: period === ResourceUsageComponent.DEFAULT_PERIOD ? null : period,
                    waste: waste === 'memory' ? 'memory' : null
                }
            };
        });
    }

    static oomRows(jobs: Array<JobResourceAggregate>, period: string): Array<ResourceUsageOOMRow> {
        const max = jobs.reduce((m, a) => Math.max(m, a.oom_kills), 0);
        // On memory, whatever the waste ranked on: it is what these jobs lack.
        const projectQueryParams = {
            period: period === ResourceUsageComponent.DEFAULT_PERIOD ? null : period,
            waste: 'memory'
        };
        return jobs.map((a, i) => ({
            key: `${a.project_key}/${JobResourceFormat.workflowPath(a)}/${a.job_id}/${a.flavor}`,
            rank: i + 1,
            aggregate: a,
            width: JobResourceFormat.boundedPercent(a.oom_kills, max),
            runsKilled: a.verdicts?.[JobResourceVerdict.OOM] ?? 0,
            // The last run may fit: listing every job keeps it in the page.
            queryParams: { ...projectQueryParams, workflow: JobResourceFormat.workflowPath(a), all: 'true' },
            projectQueryParams
        }));
    }

    private navigate(queryParams: { [key: string]: any }): void {
        this._router.navigate([], { relativeTo: this._activatedRoute, queryParams, queryParamsHandling: 'merge' });
    }
}
