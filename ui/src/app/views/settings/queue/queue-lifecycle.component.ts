import { ChangeDetectionStrategy, Component, Input } from '@angular/core';
import { V2QueueCount } from 'app/service/queue/queue.service';
import { QueueStatsComponent } from './queue-stats.component';
import { QueueV2Component } from './queue-v2.component';

export class QueueLifecycleState {
    status: string;
    caption?: string;
    color: string;
    count: number;
}

/** See job-activity.md §1.2. */
@Component({
    standalone: false,
    selector: 'app-queue-lifecycle',
    templateUrl: './queue-lifecycle.html',
    styleUrls: ['./queue-lifecycle.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class QueueLifecycleComponent {
    static readonly STATES = [
        { status: 'Blocked', caption: 'Held by a gate or a concurrency rule' },
        { status: 'Waiting', caption: 'Waiting for a hatchery to take it' },
        { status: 'Scheduling', caption: 'A hatchery is starting its worker' },
        { status: 'Building', caption: 'Running on a worker' }
    ];

    /** null until loaded. */
    @Input() counts: Array<V2QueueCount>;

    get states(): Array<QueueLifecycleState> {
        return QueueLifecycleComponent.STATES.map(s => ({
            ...s,
            color: QueueV2Component.statusColor(s.status),
            count: this.count(s.status)
        }));
    }

    get retrying(): QueueLifecycleState {
        const status = QueueStatsComponent.RETRYING;
        return {
            status,
            color: QueueV2Component.statusColor(status),
            count: this.count(status)
        };
    }

    /** null while not loaded, shown as a dash: QueueStatsComponent.count answers 0 for missing counts. */
    count(status: string): number {
        return this.counts ? QueueStatsComponent.count(this.counts, status) : null;
    }

    trackState(state: QueueLifecycleState): string {
        return state.status;
    }
}
