import { ChangeDetectionStrategy, Component, HostBinding, Input } from '@angular/core';

/** Drawn against the limit, never against the data, see job-resource-report.md §5.2. */
@Component({
    standalone: false,
    selector: 'app-capacity-meter',
    templateUrl: './capacity-meter.html',
    styleUrls: ['./capacity-meter.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class CapacityMeterComponent {
    @Input() label: string;
    /** The figures, `12 / 50`. */
    @Input() value: string;
    /** Share of the limit, from 0 to 100; no line is drawn without one. */
    @Input() percent: number;
    /** No limit: `/ ∞` follows the figures. */
    @Input() unlimited = false;
    @Input() reached = false;
    @Input() over = false;
    @Input() usage = false;
    @Input() caption: string;
    /** Single line layout, for small boxes. */
    @HostBinding('class.inline') @Input() inline = false;

    get hasBar(): boolean {
        return this.percent !== null && this.percent !== undefined && !isNaN(this.percent);
    }

    get bounded(): number {
        return Math.min(100, Math.max(0, this.percent ?? 0));
    }
}
