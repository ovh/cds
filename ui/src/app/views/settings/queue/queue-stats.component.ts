import { AfterViewChecked, ChangeDetectionStrategy, Component, ElementRef, Input, OnChanges, QueryList, ViewChildren } from '@angular/core';
import { V2QueueCount, V2QueueStats } from 'app/service/queue/queue.service';
import { QueueSearch } from './queue-search';

export class QueueStatRow {
    value: string;
    count: number;
    width: string;
    color?: string;
    /** The list is narrowed to this value. */
    active: boolean;
}

export class QueueStatGroup {
    key: string;
    label: string;
    tip: string;
    rows: Array<QueueStatRow>;
}

/** See job-queue.md §1.5, §1.7. */
@Component({
    standalone: false,
    selector: 'app-queue-stats',
    templateUrl: './queue-stats.html',
    styleUrls: ['./queue-stats.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class QueueStatsComponent implements OnChanges, AfterViewChecked {
    static readonly RETRYING = 'Retrying';

    @Input() stats: V2QueueStats;
    @Input() heading = 'Live breakdown';
    /** Names the queue counted, in the tips. */
    @Input() queueName = 'queue';
    /** In the order a job goes through them; Retrying is added when some are. */
    @Input() statuses: Array<string> = [];
    @Input() statusColor: (status: string) => string = () => 'default';
    @Input() search: QueueSearch;
    /** Toggles the value in the search, see job-queue.md §1.5. */
    @Input() paramsFor: (key: string, value: string) => { [key: string]: any } = () => ({});

    groups: Array<QueueStatGroup> = [];
    headingTip: string;

    @ViewChildren('rows') rowsElements: QueryList<ElementRef<HTMLElement>>;

    ngOnChanges(): void {
        const statuses = [...this.statuses];
        if (QueueStatsComponent.count(this.stats?.by_status, QueueStatsComponent.RETRYING) > 0) {
            statuses.push(QueueStatsComponent.RETRYING);
        }
        const byStatus = statuses.map(status => <V2QueueCount>{
            value: status,
            count: QueueStatsComponent.count(this.stats?.by_status, status)
        });
        const all = `over the whole ${this.queueName} you can see`;
        this.headingTip = `Live counts ${all}, updated as jobs come and go. Your search does not narrow them: ` +
            'click a value to add it to the search, or to take it out.';
        this.groups = [
            this.group('project', 'Project', `Jobs per project, whatever their status, ${all}.`, this.stats?.by_project),
            this.group('hatchery', 'Hatchery', `Jobs per hatchery that took them, whatever their status, ${all}. ` +
                'Jobs no hatchery took yet are not counted.', this.stats?.by_hatchery),
            this.stats?.by_region ?
                this.group('region', 'Region', `Jobs per region, whatever their status, ${all}.`, this.stats.by_region) : null,
            this.group('status', 'Status', `Jobs per status, whatever their project, ${all}.`, byStatus, this.statusColor)
        ].filter(g => !!g);
    }

    ngAfterViewChecked(): void {
        this.rowsElements?.forEach(r => this.updateScroll(r.nativeElement));
    }

    /** Classes set on the element, outside change detection: they follow the scroll, not the data. */
    updateScroll(rows: HTMLElement): void {
        const frame = rows.parentElement;
        frame.classList.toggle('more-above', rows.scrollTop > 1);
        frame.classList.toggle('more-below', rows.scrollTop + rows.clientHeight < rows.scrollHeight - 1);
    }

    group(key: string, label: string, tip: string, counts: Array<V2QueueCount>, color?: (value: string) => string): QueueStatGroup {
        const all = counts ?? [];
        const max = all.reduce((m, c) => Math.max(m, c.count), 0);
        const active = this.search ? this.search.values(key) : [];
        return {
            key,
            label,
            tip,
            rows: all.map(c => <QueueStatRow>{
                value: c.value,
                count: c.count,
                width: `${max > 0 ? (c.count / max) * 100 : 0}%`,
                color: color ? color(c.value) : null,
                active: active.indexOf(c.value) !== -1
            })
        };
    }

    static count(counts: Array<V2QueueCount>, status: string): number {
        return counts?.find(c => c.value === status)?.count ?? 0;
    }
}
