import { ChangeDetectionStrategy, Component, Input } from '@angular/core';
import { JobResourceFormat, JobResourceWaste } from 'app/model/job-resource.model';

/** `usedMissing` is only needed by the sizes: the figures in hours are always given. */
type SizeFitTexts = { usedMissing?: string, requestedMissing: string, used: string };

/** What a job requested next to the most it used, or in hours what it reserved and used, see job-resource-report.md §5.4. */
@Component({
    standalone: false,
    selector: 'app-resource-size-fit',
    templateUrl: './size-fit.html',
    styleUrls: ['./size-fit.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class SizeFitComponent {
    static readonly TEXTS: { [kind in JobResourceWaste]: SizeFitTexts } = {
        cpu: {
            usedMissing: 'Not measured: no run reported its CPU usage',
            requestedMissing: 'Not known: no run reported a CPU limit',
            used: 'at the 95th percentile'
        },
        memory: {
            usedMissing: 'Not measured: no run reported its memory usage',
            requestedMissing: 'Not known: no run reported a memory size',
            used: 'at peak'
        }
    };

    static readonly HOURS_TEXTS: { [kind in JobResourceWaste]: SizeFitTexts } = {
        cpu: {
            requestedMissing: 'No CPU reserved: the runs had no CPU limit',
            used: 'on average over the building time'
        },
        memory: {
            requestedMissing: 'Not known: no run reported a memory size',
            used: 'up to the peak of each run'
        }
    };

    @Input() kind: JobResourceWaste = 'cpu';
    @Input() used: number;
    @Input() requested: number;
    /** Core-seconds and byte-seconds instead of cores and bytes. */
    @Input() hours = false;

    get texts(): SizeFitTexts {
        const texts = this.hours ? SizeFitComponent.HOURS_TEXTS : SizeFitComponent.TEXTS;
        return texts[this.kind] ?? texts.cpu;
    }

    get hasUsed(): boolean {
        return this.used !== null && this.used !== undefined;
    }

    get hasRequested(): boolean {
        return !!this.requested;
    }

    get usedText(): string {
        if (this.hours) {
            return this.format(this.used) + (this.hasRequested ? '' : this.unit);
        }
        if (this.kind === 'memory') {
            return JobResourceFormat.bytes(this.used);
        }
        return JobResourceFormat.cores(this.used) + (this.hasRequested ? '' : ' vCPU');
    }

    get requestedText(): string {
        if (this.hours) {
            return this.format(this.requested) + this.unit;
        }
        return this.kind === 'memory' ? JobResourceFormat.bytes(this.requested) : `${JobResourceFormat.cores(this.requested)} vCPU`;
    }

    /** A sliver stays visible for a usage too small to show against its request. */
    get percent(): number {
        return this.used > 0 ? Math.max(2, JobResourceFormat.boundedPercent(this.used, this.requested)) : 0;
    }

    get description(): string {
        if (this.hours) {
            const used = `${this.format(this.used)}${this.unit} used ${this.texts.used}`;
            const reserved = this.hasRequested ? `${this.requestedText} reserved` : this.texts.requestedMissing.toLowerCase();
            const share = this.hasUsed && this.hasRequested ? ` (${JobResourceFormat.percent(this.used / this.requested)})` : '';
            return `${used}; ${reserved}${share}`;
        }
        const used = this.hasUsed ?
            `${this.kind === 'memory' ? JobResourceFormat.bytes(this.used) : JobResourceFormat.cores(this.used) + ' vCPU'} used at most, ${this.texts.used}` :
            `used ${this.texts.usedMissing.toLowerCase()}`;
        const requested = this.hasRequested ? `${this.requestedText} requested` : `requested ${this.texts.requestedMissing.toLowerCase()}`;
        const share = this.hasUsed && this.hasRequested ? ` (${JobResourceFormat.percent(this.used / this.requested)})` : '';
        return `${used}; ${requested}${share}`;
    }

    private get unit(): string {
        return this.kind === 'memory' ? ' GiB-h' : ' core-h';
    }

    private format(value: number): string {
        return this.kind === 'memory' ? JobResourceFormat.gibHours(value) : JobResourceFormat.coreHours(value);
    }
}
