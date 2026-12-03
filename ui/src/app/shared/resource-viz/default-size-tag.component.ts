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

    readonly descriptionId = `default-size-tag-${DefaultSizeTagComponent.nextID++}`;
    readonly description = 'Neither the job nor its worker model asked for a size: the hatchery picked its default one.';
    visible = false;
}
