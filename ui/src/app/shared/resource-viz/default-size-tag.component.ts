import { ChangeDetectionStrategy, Component, HostBinding, Input } from '@angular/core';

@Component({
    standalone: false,
    selector: 'app-default-size-tag',
    template: `
      <nz-tag class="tag" tabindex="0" [attr.aria-describedby]="descriptionId" nz-tooltip [nzTooltipTitle]="description"
        [nzTooltipTrigger]="null" [nzTooltipVisible]="visible" (mouseenter)="visible = true" (mouseleave)="visible = false"
        (focus)="visible = true" (blur)="visible = false" (keydown.escape)="visible = false">Default size</nz-tag>
      <span class="cds-sr-only" [id]="descriptionId">{{description}}</span>
    `,
    styleUrls: ['./default-size-tag.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class DefaultSizeTagComponent {
    static nextID = 0;

    /** On a surface that is dark whatever the theme, as the job panel. */
    @HostBinding('class.dark') @Input() dark = false;

    /** On a set of runs, as the aggregations of job-resource-report.md §3.1. */
    @Input() aggregated = false;

    readonly descriptionId = `default-size-tag-${DefaultSizeTagComponent.nextID++}`;
    visible = false;

    get description(): string {
        return this.aggregated ?
            'Some runs got the hatchery default size: neither the job nor its worker model asked for one.' :
            'Neither the job nor its worker model asked for a size: the hatchery picked its default one.';
    }
}
