import { ChangeDetectionStrategy, Component, Input } from '@angular/core';
import { V2QueueCount, V2QueueStats } from 'app/service/queue/queue.service';
import { QueueSearch } from './queue-search';
import { QueueV1Component } from './queue-v1.component';
import { QueueV2Component } from './queue-v2.component';

export class QueueStatusCount {
    status: string;
    color: string;
    count: number;
    active: boolean;
    params: { [key: string]: any };
}

/** See job-queue.md §1.7. */
@Component({
    standalone: false,
    selector: 'app-queue-status-counts',
    templateUrl: './queue-status-counts.html',
    styleUrls: ['./queue-status-counts.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class QueueStatusCountsComponent {
    static readonly STATUSES = ['Blocked', 'Waiting', 'Scheduling', 'Building'];
    static readonly LEGACY_STATUSES = ['Waiting', 'Building'];
    static readonly RETRYING = 'Retrying';

    /** null until loaded. */
    @Input() stats: V2QueueStats;
    @Input() search: QueueSearch;
    @Input() legacy = false;

    get counts(): Array<QueueStatusCount> {
        return this.legacy ? this.legacyCounts : this.jobsCounts;
    }

    private get jobsCounts(): Array<QueueStatusCount> {
        const statuses = [...QueueStatusCountsComponent.STATUSES];
        if (QueueStatusCountsComponent.count(this.stats?.by_status, QueueStatusCountsComponent.RETRYING) > 0) {
            statuses.push(QueueStatusCountsComponent.RETRYING);
        }
        return statuses.map(status => ({
            status,
            color: QueueV2Component.statusColor(status),
            count: QueueStatusCountsComponent.count(this.stats ? this.stats.by_status ?? [] : null, status),
            active: QueueStatusCountsComponent.isActive(this.search, status),
            params: { ...(this.search?.paramsWith('status', status) ?? {}), page: null }
        }));
    }

    private get legacyCounts(): Array<QueueStatusCount> {
        return QueueStatusCountsComponent.LEGACY_STATUSES.map(status => ({
            status,
            color: QueueV1Component.statusColor(status),
            count: QueueStatusCountsComponent.count(this.stats ? this.stats.by_status ?? [] : null, status),
            active: QueueStatusCountsComponent.isActive(this.search, status),
            params: this.search?.paramsWith('status', status) ?? {}
        }));
    }

    /** null, not 0, while the counts are not loaded. */
    static count(counts: Array<V2QueueCount>, status: string): number {
        if (!counts) {
            return null;
        }
        return counts.find(c => c.value === status)?.count ?? 0;
    }

    static isActive(search: QueueSearch, status: string): boolean {
        return !!search && search.values('status').indexOf(status) !== -1;
    }

    trackCount(c: QueueStatusCount): string {
        return c.status;
    }
}
