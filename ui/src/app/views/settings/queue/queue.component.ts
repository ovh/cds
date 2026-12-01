import { ChangeDetectionStrategy, ChangeDetectorRef, Component, inject, OnDestroy, OnInit } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';
import { Store } from '@ngxs/store';
import { PathItem } from 'app/shared/breadcrumb/breadcrumb.component';
import { AutoUnsubscribe } from 'app/shared/decorator/autoUnsubscribe';
import { FilterText } from 'app/shared/input/input-filter.component';
import { AuthenticationState } from 'app/store/authentication.state';
import { Subscription } from 'rxjs';
import { QueueSearch } from './queue-search';

/** Owns the URL only, each queue owns the rest, see job-queue.md §1.2. */
@Component({
    standalone: false,
    selector: 'app-queue',
    templateUrl: './queue.component.html',
    styleUrls: ['./queue.component.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
@AutoUnsubscribe()
export class QueueComponent implements OnInit, OnDestroy {
    static readonly LEGACY_PREFIX = 'legacy-';

    static readonly PAGE_PARAM = 'page';

    static readonly DEFAULT_FILTER_TEXT = 'status:Waiting status:Scheduling';
    static readonly DEFAULT_LEGACY_FILTER_TEXT = 'status:Waiting';

    queryParamsSubscription: Subscription;

    path: Array<PathItem>;

    search: QueueSearch = new QueueSearch(QueueComponent.DEFAULT_FILTER_TEXT);
    searchLegacy: QueueSearch = new QueueSearch(
        QueueComponent.DEFAULT_LEGACY_FILTER_TEXT, QueueComponent.LEGACY_PREFIX);
    pageIndex: number = 1;

    seesAll = false;

    /** Defaults apply on first open only: an emptied search means every status, see job-queue.md §2.5. */
    private opened = false;

    private _activatedRoute = inject(ActivatedRoute);
    private _cd = inject(ChangeDetectorRef);
    private _router = inject(Router);
    private _store = inject(Store);

    constructor() {
        // Mirrors the API rule, see job-queue.md §3.
        this.seesAll = !!this._store.selectSnapshot(AuthenticationState.summary)?.isMaintainer();
        this.path = [<PathItem>{
            translate: 'common_settings'
        }, <PathItem>{
            text: 'Current CDS jobs queue'
        }];
    }

    ngOnDestroy(): void { } // Should be set to use @AutoUnsubscribe with AOT

    ngOnInit(): void {
        this.queryParamsSubscription = this._activatedRoute.queryParams.subscribe(values => {
            this.pageIndex = QueueComponent.pageIndex(values);

            const text = QueueComponent.searchText(values, '');
            const legacyText = QueueComponent.searchText(values, QueueComponent.LEGACY_PREFIX);
            this.search = new QueueSearch(
                !this.opened && text === '' ? QueueComponent.DEFAULT_FILTER_TEXT : text);
            this.searchLegacy = new QueueSearch(
                !this.opened && legacyText === '' ? QueueComponent.DEFAULT_LEGACY_FILTER_TEXT : legacyText,
                QueueComponent.LEGACY_PREFIX);
            this.opened = true;

            this._cd.markForCheck();
        });
    }

    static searchText(values: { [key: string]: any }, prefix: string): string {
        const mine: { [key: string]: any } = {};
        Object.keys(values ?? {}).forEach(key => {
            if (prefix === '') {
                // The unprefixed search takes every param that belongs to no other one.
                if (key.indexOf(QueueComponent.LEGACY_PREFIX) === 0) {
                    return;
                }
            } else if (key.indexOf(prefix) !== 0) {
                return;
            }
            const name = key.substring(prefix.length);
            if (name !== QueueComponent.PAGE_PARAM) {
                mine[name] = values[key];
            }
        });
        return FilterText.fromQueryParams(mine);
    }

    static pageIndex(values: { [key: string]: any }): number {
        const value = values[QueueComponent.PAGE_PARAM];
        return value ? parseInt(value, 10) : 1;
    }

    searchChange(text: string): void {
        this.search = new QueueSearch(text);
        this.pageIndex = 1;
        this.saveSearchInQueryParams();
    }

    searchLegacyChange(text: string): void {
        this.searchLegacy = new QueueSearch(text, QueueComponent.LEGACY_PREFIX);
        this.saveSearchInQueryParams();
    }

    pageIndexChange(index: number): void {
        this.pageIndex = index;
        this.saveSearchInQueryParams();
    }

    saveSearchInQueryParams(): void {
        const queryParams = { ...this.search.queryParams(), ...this.searchLegacy.queryParams() };
        if (this.pageIndex > 1) {
            queryParams[QueueComponent.PAGE_PARAM] = this.pageIndex;
        }
        this._router.navigate([], {
            relativeTo: this._activatedRoute,
            queryParams
        });
    }
}
