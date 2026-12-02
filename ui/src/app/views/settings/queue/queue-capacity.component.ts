import { HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectionStrategy, ChangeDetectorRef, Component, inject, OnInit } from '@angular/core';
import { HatcheryLimit, JobResourceFormat, RegionCapacity } from 'app/model/job-resource.model';
import { JobResourceService } from 'app/service/job-resource/job-resource.service';
import { ErrorUtils } from 'app/shared/error.utils';
import { NzMessageService } from 'ng-zorro-antd/message';
import { lastValueFrom } from 'rxjs';

export class RegionCapacityCard {
    capacity: RegionCapacity;
    key: string;
    declining: string;
    /** No hatchery serves the type right now: its zero maximums mean nothing. */
    noHatchery: boolean;
    workers: { value: string, percent: number, unlimited: boolean, reached: boolean, over: boolean };
    vcpu: { value: string, percent: number, unlimited: boolean, reached: boolean, over: boolean };
    efficiency: { value: string, percent: number };
}

/** Loads on init, then when the page refreshes, see job-activity.md §1.3 and §2. */
@Component({
    standalone: false,
    selector: 'app-queue-capacity',
    templateUrl: './queue-capacity.html',
    styleUrls: ['./queue-capacity.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class QueueCapacityComponent implements OnInit {
    readonly cpuUsedCaption = 'CPU used by the running jobs, out of the vCPU allocated to them';

    cards: Array<RegionCapacityCard> = [];
    loaded = false;

    private request = 0;
    private applied = 0;
    private failing = false;

    private _cd = inject(ChangeDetectorRef);
    private _jobResourceService = inject(JobResourceService);
    private _messageService = inject(NzMessageService);

    ngOnInit(): void {
        this.load();
    }

    /** A response older than the one displayed is dropped; a failure is told once until a read succeeds. */
    async load() {
        const request = ++this.request;
        try {
            const capacities = await lastValueFrom(this._jobResourceService.getRegionsCapacity()) ?? [];
            if (request < this.applied) {
                return;
            }
            this.applied = request;
            this.cards = capacities.map(c => QueueCapacityComponent.card(c)).sort(QueueCapacityComponent.compare);
            this.failing = false;
        } catch (e) {
            if (request < this.applied) {
                return;
            }
            // 403: the overview is not open to this user, the page hides it on its own answer.
            if (!(e instanceof HttpErrorResponse && e.status === 403) && !this.failing) {
                this.failing = true;
                this._messageService.error(`Unable to get the capacity of the regions: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
            }
        }
        this.loaded = true;
        this._cd.markForCheck();
    }

    trackCard(card: RegionCapacityCard): string {
        return card.key;
    }

    static compare(a: RegionCapacityCard, b: RegionCapacityCard): number {
        const rank = (c: RegionCapacityCard) => (c.capacity.jobs_waiting > 0 ? 2 : 0) + (c.declining ? 1 : 0);
        return rank(b) - rank(a)
            || b.capacity.jobs_waiting - a.capacity.jobs_waiting
            || a.capacity.region.localeCompare(b.capacity.region)
            || a.capacity.model_type.localeCompare(b.capacity.model_type);
    }

    static card(c: RegionCapacity): RegionCapacityCard {
        const reached = c.limit_reached ?? [];
        const efficiency = c.efficiency ?? null;
        return {
            capacity: c,
            key: `${c.region}/${c.model_type}`,
            declining: JobResourceFormat.limitsLabel(reached),
            noHatchery: !(c.hatcheries > 0),
            workers: {
                value: c.max_workers > 0 ? `${c.workers} / ${c.max_workers}` : `${c.workers}`,
                percent: c.max_workers > 0 ? JobResourceFormat.boundedPercent(c.workers, c.max_workers) : null,
                unlimited: !(c.max_workers > 0),
                reached: reached.indexOf(HatcheryLimit.Workers) !== -1,
                over: c.max_workers > 0 && c.workers > c.max_workers
            },
            vcpu: c.max_vcpu > 0 || c.vcpu > 0 ? {
                value: c.max_vcpu > 0 ? `${c.vcpu} / ${c.max_vcpu}` : `${c.vcpu}`,
                percent: c.max_vcpu > 0 ? JobResourceFormat.boundedPercent(c.vcpu, c.max_vcpu) : null,
                unlimited: !(c.max_vcpu > 0),
                reached: reached.indexOf(HatcheryLimit.VCPU) !== -1,
                over: c.max_vcpu > 0 && c.vcpu > c.max_vcpu
            } : null,
            efficiency: efficiency !== null ? {
                value: JobResourceFormat.percent(efficiency),
                percent: Math.min(100, Math.max(0, efficiency * 100))
            } : null
        };
    }
}
