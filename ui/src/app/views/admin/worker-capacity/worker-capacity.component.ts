import { ChangeDetectionStrategy, ChangeDetectorRef, Component, inject, OnDestroy, OnInit } from '@angular/core';
import { HatcheryCapacityView, HatcheryLimit, JobResourceFormat } from 'app/model/job-resource.model';
import { JobResourceService } from 'app/service/job-resource/job-resource.service';
import { PathItem } from 'app/shared/breadcrumb/breadcrumb.component';
import { AutoUnsubscribe } from 'app/shared/decorator/autoUnsubscribe';
import { ErrorUtils } from 'app/shared/error.utils';
import { NzMessageService } from 'ng-zorro-antd/message';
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

export class HatcheryCard {
    view: HatcheryCapacityView;
    meters: Array<HatcheryMeter>;
    declining: string;
}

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

    path: Array<PathItem> = [<PathItem>{ translate: 'common_admin' }, <PathItem>{ text: 'Worker capacity' }];

    loading = false;
    loaded = false;
    cards: Array<HatcheryCard> = [];
    refreshSubscription: Subscription;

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

    trackCard(card: HatcheryCard): string {
        return card.view.hatchery_id;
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
        return {
            view,
            meters,
            declining: JobResourceFormat.limitsLabel(reached)
        };
    }
}
