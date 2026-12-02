import { ChangeDetectionStrategy, Component, Input } from '@angular/core';
import { V2QueueCount, V2QueueStats } from 'app/service/queue/queue.service';

export class QueueStatRow {
    value: string;
    count: number;
    width: string;
}

export class QueueStatGroup {
    key: string;
    label: string;
    rows: Array<QueueStatRow>;
}

/** See job-queue.md §1.5. */
@Component({
    standalone: false,
    selector: 'app-queue-stats',
    templateUrl: './queue-stats.html',
    styleUrls: ['./queue-stats.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class QueueStatsComponent {
    @Input() set stats(value: V2QueueStats) {
        this.groups = [
            QueueStatsComponent.group('project', 'Project', value?.by_project),
            QueueStatsComponent.group('hatchery', 'Hatchery', value?.by_hatchery)
        ];
    }

    @Input() heading = 'Stats';

    @Input() paramsFor: (key: string, value: string) => { [key: string]: any } = () => ({});

    groups: Array<QueueStatGroup> = [];

    static group(key: string, label: string, counts: Array<V2QueueCount>): QueueStatGroup {
        const all = counts ?? [];
        const max = all.reduce((m, c) => Math.max(m, c.count), 0);
        return {
            key,
            label,
            rows: all.map(c => <QueueStatRow>{
                value: c.value,
                count: c.count,
                width: `${max > 0 ? (c.count / max) * 100 : 0}%`
            })
        };
    }
}
