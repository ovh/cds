import { ChangeDetectionStrategy, Component, HostBinding, Input, TemplateRef } from '@angular/core';

@Component({
    standalone: false,
    selector: 'app-info-tip',
    template: `
      <span class="info" tabindex="0" role="img" [attr.aria-label]="text" nz-tooltip [nzTooltipTitle]="content ?? text"
        [nzTooltipTrigger]="null" [nzTooltipVisible]="visible" (mouseenter)="visible = true" (mouseleave)="visible = false"
        (focus)="visible = true" (blur)="visible = false" (keydown.escape)="visible = false"
        (click)="$event.stopPropagation()" (keydown.enter)="$event.stopPropagation()" (keydown.space)="stop($event)">
        <span nz-icon nzType="info-circle" nzTheme="outline" aria-hidden="true"></span>
      </span>
    `,
    styles: [`
      :host { display: inline-flex; }
      .info { display: inline-flex; align-items: center; color: inherit; opacity: 0.75; cursor: help; font-size: 14px; font-weight: normal; }
      .info:hover, .info:focus-visible { opacity: 1; }
      .info:focus-visible { outline: 2px solid #1677ff; outline-offset: 2px; border-radius: 2px; }
      :host(.dark) .info { opacity: 1; }
      :host(.dark) .info:focus-visible { outline-color: #ffff91; }
    `],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class InfoTipComponent {
    @Input() text: string;
    /** Laid out content of the tooltip; `text` stays what screen readers are told. */
    @Input() content: TemplateRef<void>;
    /** On a surface that is dark whatever the theme, as the job panel. */
    @HostBinding('class.dark') @Input() dark = false;
    visible = false;

    /** Inside a sortable header, a tip must not sort the column. */
    stop(event: Event): void {
        event.stopPropagation();
        event.preventDefault();
    }
}
