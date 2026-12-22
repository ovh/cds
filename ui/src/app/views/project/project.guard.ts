import { Location } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { ActivatedRouteSnapshot, CanActivateFn, Router, RouterStateSnapshot, UrlTree } from '@angular/router';
import { Store } from '@ngxs/store';
import { LoadOpts } from 'app/model/project.model';
import { AuthenticationService } from 'app/service/authentication/authentication.service';
import { FeatureService } from 'app/service/feature/feature.service';
import { V2ProjectService } from 'app/service/projectv2/project.service';
import { RouterService } from 'app/service/services.module';
import { ErrorUtils } from 'app/shared/error.utils';
import { AuthenticationState } from 'app/store/authentication.state';
import { SetCurrentProjectV2 } from 'app/store/project-v2.action';
import { FetchProject } from 'app/store/project.action';
import { ProjectState } from 'app/store/project.state';
import { NzMessageService } from 'ng-zorro-antd/message';
import { NzModalService } from 'ng-zorro-antd/modal';
import { firstValueFrom, lastValueFrom, Observable, of, throwError } from 'rxjs';
import { catchError, map, tap } from 'rxjs/operators';
import { LEGACY_HOME_QUERY_PARAMS } from './project-navigation';

@Injectable()
export class ProjectGuard {

    _store = inject(Store);
    _router = inject(Router);
    _location = inject(Location);
    _routerService = inject(RouterService);
    _v2ProjectService = inject(V2ProjectService);
    _authenticationService = inject(AuthenticationService);
    _modalService = inject(NzModalService);
    _messageService = inject(NzMessageService);

    constructor() { }

    async loadProject(state: RouterStateSnapshot): Promise<boolean | UrlTree> {
        const params = this._routerService.getRouteSnapshotParams({}, state.root);
        const opts = [
            new LoadOpts('withApplicationNames', 'application_names'),
            new LoadOpts('withPipelineNames', 'pipeline_names'),
            new LoadOpts('withWorkflowNames', 'workflow_names'),
            new LoadOpts('withEnvironmentNames', 'environment_names'),
            new LoadOpts('withLabels', 'labels')
        ];

        try {
            await lastValueFrom(this._store.dispatch(new FetchProject({
                projectKey: params['key'],
                opts
            })));

            await firstValueFrom(this._store.selectOnce(ProjectState.projectSnapshot));
        } catch (e) {
            if (e instanceof HttpErrorResponse) {
                if (e?.error?.id === 194) {
                    // MFA required error, let the ErrorInterceptor handle it
                    return false;
                }
                if ((e.status === 403 || e.status === 404) && await this.needsMaintainer(params['key'])) {
                    await this.proposeMaintainer(state.url);
                    // Declined: stay on the current page, or go home when the link was opened in a new tab
                    return this._router.navigated ? false : this._router.createUrlTree(['/']);
                }
            }
        }

        return true; // Always try to load the project using v1 to detect if user have the permission to access it
    }

    canActivate(
        route: ActivatedRouteSnapshot,
        state: RouterStateSnapshot
    ): Promise<boolean | UrlTree> {
        return this.loadProject(state);
    }

    /** The project is not readable through the as-code permissions either, and the user can raise the session. */
    async needsMaintainer(key: string): Promise<boolean> {
        const auth = this._store.selectSnapshot(AuthenticationState.summary);
        if (auth.isMaintainer() || !auth.availableRings().includes('MAINTAINER')) {
            return false;
        }
        try {
            await lastValueFrom(this._v2ProjectService.get(key));
            return false;
        } catch (e) {
            return e instanceof HttpErrorResponse && e?.error?.id !== 194 && (e.status === 403 || e.status === 404);
        }
    }

    /** Resolves once declined; when accepted, the page is loaded again on the given url. */
    async proposeMaintainer(url: string): Promise<void> {
        const modal = this._modalService.confirm({
            nzTitle: 'Switch to maintainer?',
            nzContent: 'This project does not exist or you cannot read it as a regular user. '
                + 'Your session can act as maintainer to open it, until you change it back from the account menu.',
            nzOkText: 'Switch to maintainer',
            nzCancelText: 'Cancel',
            nzOnOk: async () => {
                try {
                    await lastValueFrom(this._authenticationService.setSessionRing('MAINTAINER'));
                } catch (e) {
                    this._messageService.error(`Unable to switch ring: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
                    return false;
                }
                // The address bar only shows the url once the guards have passed
                if (this._location.path(true) !== url) {
                    this._location.go(url);
                }
                // Reload so that every view and the websocket pick up the new ring
                window.location.reload();
                // Keep the modal open, and the navigation pending, until the page unloads
                return new Promise<boolean>(() => { });
            }
        });
        await lastValueFrom(modal.afterClose, { defaultValue: null });
    }
}

/** See project-navigation.md §2. */
export const projectHomeGuard: CanActivateFn = (route: ActivatedRouteSnapshot, state: RouterStateSnapshot): UrlTree => {
    const key = inject(RouterService).getRouteSnapshotParams({}, state.root)['key'];
    const router = inject(Router);
    if (LEGACY_HOME_QUERY_PARAMS.some(p => route.queryParams[p] !== undefined)) {
        return router.createUrlTree(['/project', key, 'legacy'], { queryParams: route.queryParams });
    }
    return router.createUrlTree(['/project', key, 'run']);
};

/** See job-resource-report.md §4.1. */
export const projectResourcesGuard: CanActivateFn = (route: ActivatedRouteSnapshot, state: RouterStateSnapshot): Observable<boolean | UrlTree> => {
    const key = inject(RouterService).getRouteSnapshotParams({}, state.root)['key'];
    const router = inject(Router);
    const auth = inject(Store).selectSnapshot(AuthenticationState.summary);
    return inject(FeatureService).isJobResourceReportVisible(key, auth).pipe(
        map(visible => visible || router.createUrlTree(['/project', key]))
    );
};

@Injectable()
export class ProjectExistsGuard {

    _store = inject(Store);
    _router = inject(Router);
    _routerService = inject(RouterService)

    constructor() { }

    loadProject(state: RouterStateSnapshot): boolean | UrlTree {
        if (!this._store.selectSnapshot(ProjectState.projectSnapshot)) {
            const params = this._routerService.getRouteSnapshotParams({}, state.root);
            return this._router.createUrlTree(['/project', params['key'], 'run']);
        }
        return true;
    }

    canActivate(
        route: ActivatedRouteSnapshot,
        state: RouterStateSnapshot
    ): Observable<boolean | UrlTree> | Promise<boolean | UrlTree> | boolean | UrlTree {
        return this.loadProject(state);
    }

    canActivateChild(
        route: ActivatedRouteSnapshot,
        state: RouterStateSnapshot
    ): Observable<boolean | UrlTree> | Promise<boolean | UrlTree> | boolean | UrlTree {
        return this.loadProject(state);
    }
}

@Injectable()
export class ProjectV2Guard {

    _store = inject(Store);
    _router = inject(Router);
    _routerService = inject(RouterService);
    _v2ProjectService = inject(V2ProjectService);

    constructor() { }

    loadProject(state: RouterStateSnapshot): Observable<boolean | UrlTree> {
        const key = this._routerService.getRouteSnapshotParams({}, state.root)['key'];

        return this._v2ProjectService.get(key)
            .pipe(
                // A project the user cannot read through the as-code permissions; other errors, such
                // as a required MFA, are left to the error interceptor.
                catchError(e => e instanceof HttpErrorResponse && (e.status === 403 || e.status === 404) ? of(null) : throwError(() => e)),
                tap(p => this._store.dispatch(new SetCurrentProjectV2(p))),
                map(p => {
                    if (p) {
                        return true;
                    }
                    // Only readable through the legacy permissions, see project-navigation.md §2
                    if (this._store.selectSnapshot(ProjectState.projectSnapshot)) {
                        return this._router.createUrlTree(['/project', key, 'legacy']);
                    }
                    return false;
                })
            );
    }

    canActivate(
        route: ActivatedRouteSnapshot,
        state: RouterStateSnapshot
    ): Observable<boolean | UrlTree> | Promise<boolean | UrlTree> | boolean | UrlTree {
        return this.loadProject(state);
    }

    canActivateChild(
        route: ActivatedRouteSnapshot,
        state: RouterStateSnapshot
    ): Observable<boolean | UrlTree> | Promise<boolean | UrlTree> | boolean | UrlTree {
        return this.loadProject(state);
    }
}
