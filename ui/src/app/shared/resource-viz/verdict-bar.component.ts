import { ChangeDetectionStrategy, Component, Input } from '@angular/core';
import { JobResourceFormat, JobResourceVerdictsBarOrder } from 'app/model/job-resource.model';

export class VerdictSegment {
    verdict: string;
    label: string;
    icon: string;
    count: number;
    share: number;
    percent: string;
}

@Component({
    standalone: false,
    selector: 'app-resource-verdict-bar',
    templateUrl: './verdict-bar.html',
    styleUrls: ['./verdict-bar.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class VerdictBarComponent {
    /** A share below which a block of the tall bar is too narrow for its label, down to a 280px wide bar. */
    static readonly MIN_LABELLED_SHARE = 0.18;

    @Input() set verdicts(value: { [verdict: string]: number }) {
        const counts = value ?? {};
        this.total = Object.keys(counts).reduce((n, v) => n + (counts[v] ?? 0), 0);
        this.segments = JobResourceVerdictsBarOrder
            .filter(v => counts[v] > 0)
            .map(v => {
                const info = JobResourceFormat.verdict(v);
                const share = counts[v] / this.total;
                return { verdict: v, label: info.label, icon: info.icon, count: counts[v], share, percent: JobResourceFormat.percent(share) };
            });
    }

    @Input() size: 'thin' | 'tall' = 'thin';
    /** What is counted, `runs` or `running jobs`. */
    @Input() unit = 'runs';
    @Input() soFar = false;

    segments: Array<VerdictSegment> = [];
    total = 0;

    readonly minLabelledShare = VerdictBarComponent.MIN_LABELLED_SHARE;

    get ariaLabel(): string {
        const parts = this.segments.map(s => `${s.label}: ${s.count} (${s.percent})`).join(', ');
        return `Verdicts${this.soFar ? ' so far' : ''} of ${this.total} ${this.unit}: ${parts}`;
    }

    tooltip(s: VerdictSegment): string {
        return `${s.label}${this.soFar ? ' so far' : ''}: ${s.count} ${this.unit}, ${s.percent}`;
    }
}
