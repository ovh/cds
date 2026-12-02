import { ChangeDetectionStrategy, Component, HostBinding, Input } from '@angular/core';

@Component({
    standalone: false,
    selector: 'app-info-tip',
    template: `
      <span class="info" tabindex="0" role="img" [attr.aria-label]="text" nz-tooltip [nzTooltipTitle]="text"
        [nzTooltipTrigger]="null" [nzTooltipVisible]="visible" (mouseenter)="visible = true" (mouseleave)="visible = false"
        (focus)="visible = true" (blur)="visible = false" (keydown.escape)="visible = false">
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
    /** On a surface that is dark whatever the theme, as the job panel. */
    @HostBinding('class.dark') @Input() dark = false;
    visible = false;
}
