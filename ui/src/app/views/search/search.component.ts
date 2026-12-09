import { ChangeDetectionStrategy, ChangeDetectorRef, Component, OnDestroy, OnInit } from "@angular/core";
import { ActivatedRoute, Router } from "@angular/router";
import { SearchResult, SearchResultType } from "app/model/search.model";
import { SearchService } from "app/service/search.service";
import { AutoUnsubscribe } from "app/shared/decorator/autoUnsubscribe";
import { ErrorUtils } from "app/shared/error.utils";
import { Filter, FilterText } from "app/shared/input/input-filter.component";
import { Store } from "@ngxs/store";
import { AuthenticationState } from "app/store/authentication.state";
import { NzMessageService } from "ng-zorro-antd/message";
import { lastValueFrom, Subscription } from "rxjs";

export class Link {
	path: Array<string>;
	params: { [key: string]: string };
}

export class DisplaySearchResult {
	result: SearchResult;
	unfold: boolean;
	defaultLink: Link;
	exploreLink: Link;
	runLink: Link;

	constructor(r: SearchResult) {
		this.result = r;
		this.generateLinks();
	}

	generateLinks(): void {
		const splitted = this.result.id.split('/');
		switch (this.result.type) {
			case SearchResultType.Workflow:
				const project = splitted.shift();
				const workflow_path = splitted.join('/');
				const vcs = splitted.shift();
				const name = splitted.pop();
				const repository = splitted.join('/');
				this.exploreLink = {
					path: ['/project', project, 'explore', 'vcs', vcs, 'repository', repository, 'workflow', name],
					params: {}
				}
				this.runLink = {
					path: ['/project', project, 'run'],
					params: { workflow: workflow_path }
				};
				this.defaultLink = this.runLink;
				break;
			case SearchResultType.WorkflowLegacy:
				this.defaultLink = {
					path: ['/project', splitted[0], 'workflow', splitted[1]],
					params: {}
				};
				break;
			case SearchResultType.Project:
				this.exploreLink = {
					path: ['/project', this.result.id, 'explore'],
					params: {}
				}
				this.runLink = {
					path: ['/project', this.result.id, 'run'],
					params: {}
				};
				this.defaultLink = {
					path: ['/project', this.result.id],
					params: {}
				}
				break;
		}
	}

	generateVariantRunLink(variant?: string): Link {
		switch (this.result.type) {
			case SearchResultType.Workflow:
				return {
					path: this.runLink.path,
					params: { ...this.runLink.params, ref: variant }
				};
			default:
				return null;
		}
	}
}

@Component({
    standalone: false,
	selector: 'app-search',
	templateUrl: './search.html',
	styleUrls: ['./search.scss'],
	changeDetection: ChangeDetectionStrategy.OnPush
})
@AutoUnsubscribe()
export class SearchComponent implements OnInit, OnDestroy {
	static DEFAULT_PAGESIZE = 30;

	queryParamsSub: Subscription;
	filters: Array<Filter> = [];
	results: Array<DisplaySearchResult> = [];
	loading: boolean;
	filterText: string = '';
	totalCount: number = 0;
	pageIndex: number = 1;
	mfa: boolean;
	mfaLabel: string;
	authSubscription: Subscription;

	constructor(
		private _searchService: SearchService,
		private _messageService: NzMessageService,
		private _cd: ChangeDetectorRef,
		private _router: Router,
		private _activatedRoute: ActivatedRoute,
		private _store: Store
	) { }

	ngOnDestroy(): void { } // Should be set to use @AutoUnsubscribe with AOT

	ngOnInit(): void {
		this.authSubscription = this._store.select(AuthenticationState.summary).subscribe(s => {
			this.mfa = !!s?.mfa;
			this.mfaLabel = this.mfa ? 'Requires MFA, validated in this browser' : 'Requires MFA, not validated in this browser: it will be asked';
			this._cd.markForCheck();
		});
		this.loadFilters();
		this.queryParamsSub = this._activatedRoute.queryParams.subscribe(values => {
			this.filterText = FilterText.fromQueryParams(values, ['page']);
			this.pageIndex = values['page'] ?? 1;
			this.search();
		});
	}

	async loadFilters() {
		this.loading = true;
		this._cd.markForCheck();

		try {
			this.filters = await lastValueFrom(this._searchService.getFilters());
		} catch (e) {
			this._messageService.error(`Unable to list search filters: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
		}

		this.loading = false;
		this._cd.markForCheck();
	}

	filterChange(v: string) {
		this.filterText = v;
	}

	submitForm(): void {
		this.saveSearchInQueryParams();
	}

	async search() {
		this.loading = true;
		this._cd.markForCheck();

		const mFilters = FilterText.toSearchParams(this.filterText);

		try {
			const res = await lastValueFrom(this._searchService.search(mFilters,
				this.pageIndex ? (this.pageIndex - 1) * SearchComponent.DEFAULT_PAGESIZE : 0,
				SearchComponent.DEFAULT_PAGESIZE));
			this.totalCount = res.totalCount;
			this.results = res.results.map(r => new DisplaySearchResult(r));
		} catch (e: any) {
			this._messageService.error(`Unable to search: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
		}
		this.loading = false;
		this._cd.markForCheck();
	}

	saveSearchInQueryParams() {
		let queryParams = FilterText.toQueryParams(this.filterText);
		if (this.pageIndex > 1) {
			queryParams['page'] = this.pageIndex;
		}

		this._router.navigate([], {
			relativeTo: this._activatedRoute,
			queryParams
		});
	}

	pageIndexChange(index: number): void {
		this.pageIndex = index;
		this._cd.markForCheck();
		this.saveSearchInQueryParams();
	}

	unfoldItem(id: string): void {
		for (let i = 0; i < this.results.length; i++) {
			if (this.results[i].result.id === id) {
				this.results[i].unfold = true;
				break;
			}
		}
		this._cd.markForCheck();
	}
}
