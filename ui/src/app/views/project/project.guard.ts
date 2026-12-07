import { HttpErrorResponse } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { ActivatedRouteSnapshot, CanActivateFn, Router, RouterStateSnapshot, UrlTree } from '@angular/router';
import { Store } from '@ngxs/store';
import { LoadOpts } from 'app/model/project.model';
import { FeatureService } from 'app/service/feature/feature.service';
import { V2ProjectService } from 'app/service/projectv2/project.service';
import { RouterService } from 'app/service/services.module';
import { AuthenticationState } from 'app/store/authentication.state';
import { SetCurrentProjectV2 } from 'app/store/project-v2.action';
import { FetchProject } from 'app/store/project.action';
import { ProjectState } from 'app/store/project.state';
import { firstValueFrom, lastValueFrom, Observable, of, throwError } from 'rxjs';
import { catchError, map, tap } from 'rxjs/operators';
import { LEGACY_HOME_QUERY_PARAMS } from './project-navigation';

@Injectable()
export class ProjectGuard {

    _store = inject(Store);
    _routerService = inject(RouterService);


    constructor() { }

    async loadProject(state: RouterStateSnapshot) {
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
            }
        }

        return true; // Always try to load the project using v1 to detect if user have the permission to access it
    }

    canActivate(
        route: ActivatedRouteSnapshot,
        state: RouterStateSnapshot
    ): Observable<boolean> | Promise<boolean> | boolean {
        return this.loadProject(state);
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
