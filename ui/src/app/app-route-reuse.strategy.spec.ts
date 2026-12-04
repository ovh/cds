import { ActivatedRouteSnapshot, Route } from '@angular/router';
import { AppRouteReuseStrategy } from './app-route-reuse.strategy';

const snapshot = (routeConfig: Route, params: { [key: string]: string }) => <ActivatedRouteSnapshot>{ routeConfig, params };

describe('AppRouteReuseStrategy', () => {
    const strategy = new AppRouteReuseStrategy();
    const project: Route = { path: ':key' };
    const run: Route = { path: ':workflowRunID' };

    it('builds the page of a project again for another project', () => {
        expect(strategy.shouldReuseRoute(snapshot(project, { key: 'NEW' }), snapshot(project, { key: 'OLD' }))).toBeFalse();
    });

    it('reuses the page of a project for the same project', () => {
        expect(strategy.shouldReuseRoute(snapshot(project, { key: 'KEY' }), snapshot(project, { key: 'KEY' }))).toBeTrue();
        expect(strategy.shouldReuseRoute(snapshot(run, { workflowRunID: '2' }), snapshot(run, { workflowRunID: '1' }))).toBeTrue();
    });

    it('never reuses another route', () => {
        expect(strategy.shouldReuseRoute(snapshot(run, {}), snapshot(project, {}))).toBeFalse();
    });
});
