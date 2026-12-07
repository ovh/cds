import { ChangeDetectionStrategy, ChangeDetectorRef, Component, inject, Input } from '@angular/core';
import { QueryParamsHandling } from '@angular/router';
import { JobResourceAggregate, JobResourceFormat, JobResourceWaste } from 'app/model/job-resource.model';

/**
 * Core-seconds for the CPU, byte-seconds for the memory, whose used part is what the peak reached.
 * Used is what is left of the reservation once the unused part is taken out, see job-resource-report.md §3.1.
 */
export class WasteBarRow {
    key: string;
    title: string;
    context: string;
    flavor: string;
    runs: number;
    allocated: number;
    used: number;
    verdicts: { [verdict: string]: number };
    link?: Array<any>;
    queryParams?: { [key: string]: any };
    linkTitle?: string;

    static fromAggregate(a: JobResourceAggregate, context: string, kind: JobResourceWaste = 'cpu'): WasteBarRow {
        const memoryAllocated = a.memory_seconds_allocated ?? 0;
        const coreAllocated = a.core_seconds_allocated ?? 0;
        return {
            key: `${a.project_key}/${a.vcs_server}/${a.repository}/${a.workflow_name}/${a.job_id}/${a.flavor}`,
            title: a.job_id,
            context,
            flavor: a.flavor,
            runs: a.runs,
            allocated: kind === 'memory' ? memoryAllocated : coreAllocated,
            used: kind === 'memory' ? Math.max(0, memoryAllocated - (a.memory_seconds_unused ?? 0)) : Math.max(0, coreAllocated - (a.core_seconds_unused ?? 0)),
            verdicts: a.verdicts
        };
    }
}

export class WasteBar {
    row: WasteBarRow;
    wasted: number;
    usedWidth: number;
    unusedWidth: number;
    usedShare: string;
    dominant: { verdict: string, share: string };
    description: string;
}

export class WasteBarTexts {
    unit: string;
    hours: string;
    used: string;
    unused: string;
    /** As in `12 used of 20 reserved`. */
    usedVerb: string;
    wasted: string;
    figure: (value: number) => string;
    hasWaste: (value: number) => boolean;
}

/** See job-resource-report.md §5.4. */
@Component({
    standalone: false,
    selector: 'app-resource-waste-bars',
    templateUrl: './waste-bars.html',
    styleUrls: ['./waste-bars.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class WasteBarsComponent {
    static readonly TEXTS: { [kind in JobResourceWaste]: WasteBarTexts } = {
        cpu: {
            unit: 'core-h',
            hours: 'core-hours',
            used: 'Used',
            unused: 'Reserved, not used',
            usedVerb: 'used',
            wasted: 'not used',
            figure: v => JobResourceFormat.coreHours(v),
            hasWaste: v => JobResourceFormat.hasWaste(v)
        },
        memory: {
            unit: 'GiB-h',
            hours: 'GiB-hours',
            used: 'Reached',
            unused: 'Reserved, never reached',
            usedVerb: 'reached',
            wasted: 'never reached',
            figure: v => JobResourceFormat.gibHours(v),
            hasWaste: v => JobResourceFormat.hasMemoryWaste(v)
        }
    };

    @Input() set rows(value: Array<WasteBarRow>) {
        this._rows = value ?? [];
        this.rank();
    }

    /** Must match the kind the rows were built for, see WasteBarRow.fromAggregate. */
    @Input() set kind(value: JobResourceWaste) {
        this.texts = WasteBarsComponent.TEXTS[value] ?? WasteBarsComponent.TEXTS.cpu;
        this.rank();
    }

    @Input() emptyText: string;
    @Input() paramsHandling: QueryParamsHandling = '';

    readonly limit = 10;
    readonly format = JobResourceFormat;
    texts: WasteBarTexts = WasteBarsComponent.TEXTS.cpu;
    ranked: Array<WasteBarRow> = [];
    bars: Array<WasteBar> = [];
    expanded = false;
    active: WasteBar = null;

    private _rows: Array<WasteBarRow> = [];
    private _cd = inject(ChangeDetectorRef);

    toggle(): void {
        this.expanded = !this.expanded;
        this.build();
    }

    show(bar: WasteBar): void {
        this.active = bar;
        this._cd.markForCheck();
    }

    hide(bar: WasteBar): void {
        if (this.active === bar) {
            this.active = null;
            this._cd.markForCheck();
        }
    }

    trackBar(bar: WasteBar): string {
        return bar.row.key;
    }

    private rank(): void {
        this.ranked = this._rows
            .map(row => ({ row, wasted: Math.max(0, row.allocated - row.used) }))
            .filter(r => this.texts.hasWaste(r.wasted))
            .sort((a, b) => b.wasted - a.wasted)
            .map(r => r.row);
        this.build();
    }

    private build(): void {
        const t = this.texts;
        const shown = this.expanded ? this.ranked : this.ranked.slice(0, this.limit);
        const max = shown.reduce((m, r) => Math.max(m, r.allocated, r.used), 0);
        this.bars = shown.map(row => {
            const wasted = Math.max(0, row.allocated - row.used);
            const usedShare = JobResourceFormat.percent(row.allocated > 0 ? row.used / row.allocated : null);
            const dominant = JobResourceFormat.dominantVerdict(row.verdicts);
            const verdict = dominant ? `, mostly ${JobResourceFormat.verdict(dominant.verdict).label.toLowerCase()} (${dominant.share} of the runs)` : '';
            return {
                row,
                wasted,
                usedWidth: max > 0 ? (Math.min(row.used, row.allocated) / max) * 100 : 0,
                unusedWidth: max > 0 ? (wasted / max) * 100 : 0,
                usedShare,
                dominant,
                description: `${row.title}, ${row.context}, ${JobResourceFormat.flavor(row.flavor)}: ${t.figure(wasted)} ${t.hours} reserved and ${t.wasted}; `
                    + `${t.figure(row.used)} ${t.usedVerb} of ${t.figure(row.allocated)} reserved (${usedShare}), over ${JobResourceFormat.runs(row.runs)}${verdict}`
            };
        });
        this._cd.markForCheck();
    }
}
