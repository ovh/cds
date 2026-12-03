import { ChangeDetectionStrategy, Component, Input } from '@angular/core';
import { JobResourceFormat } from 'app/model/job-resource.model';
import { ResourceTotals } from './resource-totals';

/** The headline figures of a period, see job-resource-report.md §5.4. */
@Component({
    standalone: false,
    selector: 'app-resource-kpis',
    templateUrl: './resource-kpis.html',
    styleUrls: ['./resource-kpis.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class ResourceKpisComponent {
    @Input() totals: ResourceTotals;

    readonly format = JobResourceFormat;
    readonly defaultSizeHint = 'Runs whose job and worker model asked for no size: the hatchery gave them its default one';
}
