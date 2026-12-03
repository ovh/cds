import { ChangeDetectionStrategy, Component, Input } from '@angular/core';

/** A flavor, or the container a job without one ran in, see job-resource-report.md §3.1. */
@Component({
    standalone: false,
    selector: 'app-resource-flavor',
    templateUrl: './flavor.html',
    styleUrls: ['./flavor.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class ResourceFlavorComponent {
    @Input() flavor: string;
    @Input() defaultSize = false;
}
