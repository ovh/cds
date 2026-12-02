import { ChangeDetectionStrategy, Component, HostBinding, Input } from '@angular/core';
import { JobResourceFormat } from 'app/model/job-resource.model';

@Component({
    standalone: false,
    selector: 'app-resource-verdict',
    templateUrl: './resource-verdict.html',
    styleUrls: ['./resource-verdict.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class ResourceVerdictComponent {
    @Input() verdict: string;
    @Input() soFar = false;
    /** Count or share written after the label, in the aggregations. */
    @Input() suffix: string;
    /** On a surface that is dark whatever the theme, as the job panel. */
    @HostBinding('class.dark') @Input() dark = false;

    visible = false;

    get info(): { label: string, icon: string, description: string } {
        return JobResourceFormat.verdict(this.verdict);
    }

    get description(): string {
        return this.info.description + (this.soFar ? ' (so far, the report is not complete yet)' : '');
    }

    get key(): string {
        return JobResourceFormat.VERDICTS[this.verdict] ? this.verdict : 'unknown';
    }
}
