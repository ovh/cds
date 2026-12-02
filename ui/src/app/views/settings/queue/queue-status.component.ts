import { ChangeDetectionStrategy, Component, Input } from '@angular/core';
import { DurationService } from '../../../../../libs/workflow-graph/src/lib/duration.service';

export class QueuePhase {
    /** Lower case: also the CSS class colouring the state. */
    key: string;
    ms: number;
}

export class QueueDate {
    label: string;
    value: string;
}

/** See job-queue.md §1.6. */
@Component({
    standalone: false,
    selector: 'app-queue-status',
    templateUrl: './queue-status.html',
    styleUrls: ['./queue-status.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class QueueStatusComponent {
    @Input() status: string;
    @Input() color: string = 'default';

    @Input() set phases(value: Array<QueuePhase>) {
        const kept = (value ?? []).filter(p => p.ms > 0);
        const total = kept.reduce((sum, p) => sum + p.ms, 0);
        this.total = total > 0 ? DurationService.durationMs(total) : '';
        this.states = total === 0 ? [] : kept.map(p => ({
            key: p.key,
            width: `${(p.ms / total) * 100}%`,
            duration: DurationService.durationMs(p.ms),
            share: `${Math.round((p.ms / total) * 100)}%`
        }));
    }

    @Input() set dates(value: Array<QueueDate>) {
        this.knownDates = (value ?? []).filter(d => !!d.value && new Date(d.value).getFullYear() > 2000);
    }

    total: string = '';
    states: Array<{ key: string, width: string, duration: string, share: string }> = [];
    knownDates: Array<QueueDate> = [];

    /** Read by a screen reader, which gets no hover card. */
    get summary(): string {
        return this.states.map(s => `${s.key} ${s.duration}`).join(', ');
    }
}
