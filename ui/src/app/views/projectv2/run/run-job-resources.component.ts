import {
    ChangeDetectionStrategy,
    ChangeDetectorRef,
    Component,
    inject,
    Input,
    OnChanges,
    OnDestroy,
    SimpleChanges
} from '@angular/core';
import { HttpErrorResponse } from '@angular/common/http';
import { JobResourceFormat, JobResourceReport } from 'app/model/job-resource.model';
import { JobResourceService } from 'app/service/job-resource/job-resource.service';
import { lastValueFrom } from 'rxjs';

/** See job-resource-report.md §5.3. */
@Component({
    standalone: false,
    selector: 'app-run-job-resources',
    templateUrl: './run-job-resources.html',
    styleUrls: ['./run-job-resources.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class RunJobResourcesComponent implements OnChanges, OnDestroy {
    static readonly REFRESH_DELAY = 10000;
    /** The API completes the report two minutes after the job ends, see job-resource-report.md §1.1. */
    static readonly MAX_READ_AFTER_END = 5 * 60 * 1000;
    /** A job is given its report when a hatchery takes it. */
    static readonly STATUSES_WITHOUT_REPORT = ['Blocked', 'Waiting'];
    static readonly RUNNING_STATUSES = ['Blocked', 'Waiting', 'Scheduling', 'Building', 'Retrying'];

    @Input() projectKey: string;
    @Input() workflowRunID: string;
    @Input() jobRunID: string;
    @Input() status: string;

    report: JobResourceReport;
    closed = false;

    readonly format = JobResourceFormat;
    readonly hostHint = 'Where the worker ran: the docker engine of a swarm hatchery. Only shown to administrators and hatchery managers.';
    readonly innerLimitHint = 'Processes killed at a memory limit set inside the virtual machine, as a container the job started with a memory limit of its own: '
        + 'the flavor did not run out of memory, so they make no out of memory verdict.';

    private timer: any;
    /** When the job was seen ended, for a report giving no end date. */
    private endSeen: number = null;
    private loading = false;
    /** Not served to this user on this project, see job-resource-report.md §4.1: never shown nor asked again. */
    private forbidden = false;
    private destroyed = false;

    private _cd = inject(ChangeDetectorRef);
    private _jobResourceService = inject(JobResourceService);

    get running(): boolean {
        return RunJobResourcesComponent.RUNNING_STATUSES.indexOf(this.status) !== -1;
    }

    get memoryAllocated(): number {
        return JobResourceReport.memoryAllocated(this.report);
    }

    get flavorName(): string {
        return this.report?.allocation?.flavor || this.report?.allocation?.flavor_requested || this.report?.flavor || '';
    }

    /** Memory without vCPU means no CPU limit. */
    get sizeParts(): Array<string> {
        const a = this.report?.allocation;
        const parts: Array<string> = [];
        if (a?.vcpu) {
            parts.push(`${this.format.cores(a.vcpu)} vCPU`);
        } else if (this.memoryAllocated) {
            parts.push('no CPU limit');
        }
        if (this.memoryAllocated) {
            parts.push(`${this.format.bytes(this.memoryAllocated)} memory`);
        }
        if (a?.disk) {
            parts.push(`${this.format.bytes(a.disk)} disk`);
        }
        return parts;
    }

    get flavorChanged(): boolean {
        const a = this.report?.allocation;
        return !!a?.flavor_requested && !!a?.flavor && a.flavor_requested !== a.flavor;
    }

    ngOnChanges(changes: SimpleChanges): void {
        if (changes['projectKey'] && changes['projectKey'].previousValue !== changes['projectKey'].currentValue) {
            this.forbidden = false;
        }
        if (changes['jobRunID'] && changes['jobRunID'].previousValue !== changes['jobRunID'].currentValue) {
            this.stop();
            this.report = null;
            this.endSeen = null;
            this.load();
            return;
        }
        if (changes['status'] && !this.timer && !this.loading) {
            this.load();
        }
    }

    ngOnDestroy(): void {
        this.destroyed = true;
        this.stop();
    }

    toggle(): void {
        this.closed = !this.closed;
    }

    private async load() {
        if (this.forbidden || !this.jobRunID || RunJobResourcesComponent.STATUSES_WITHOUT_REPORT.indexOf(this.status) !== -1) {
            return;
        }
        const jobRunID = this.jobRunID;
        this.loading = true;
        try {
            const report = await lastValueFrom(this._jobResourceService.getJobReport(this.projectKey, this.workflowRunID, jobRunID));
            if (jobRunID !== this.jobRunID) {
                return;
            }
            this.report = report;
        } catch (e) {
            // No report yet or not served: the section stays hidden. Any other error keeps what is displayed.
            if (e instanceof HttpErrorResponse && (e.status === 404 || e.status === 403) && jobRunID === this.jobRunID) {
                this.report = null;
                this.forbidden = e.status === 403;
            }
        } finally {
            this.loading = false;
        }
        this._cd.markForCheck();
        if (!this.forbidden) {
            this.schedule();
        }
    }

    private schedule(): void {
        // A job that ended without a report never gets one: the worker reports before its result.
        if (this.destroyed || this.timer || this.report?.finalized || (!this.running && !this.report)) {
            return;
        }
        if (!this.running && Date.now() - this.endedAt() > RunJobResourcesComponent.MAX_READ_AFTER_END) {
            return;
        }
        this.timer = setTimeout(() => {
            this.timer = null;
            this.load();
        }, RunJobResourcesComponent.REFRESH_DELAY);
    }

    private endedAt(): number {
        const ended = this.report?.ended ? new Date(this.report.ended) : null;
        // A date the job did not reach is either absent or zero.
        if (ended && !isNaN(ended.getTime()) && ended.getFullYear() >= 2000) {
            return ended.getTime();
        }
        this.endSeen = this.endSeen ?? Date.now();
        return this.endSeen;
    }

    private stop(): void {
        if (this.timer) {
            clearTimeout(this.timer);
            this.timer = null;
        }
    }
}
