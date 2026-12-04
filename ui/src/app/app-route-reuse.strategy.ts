import { Injectable } from '@angular/core';
import { ActivatedRouteSnapshot, BaseRouteReuseStrategy } from '@angular/router';

/**
 * The pages of a project are built again for another project rather than reused: most of them read
 * the project once, when they are created. See project-navigation.md §3.
 */
@Injectable()
export class AppRouteReuseStrategy extends BaseRouteReuseStrategy {
    override shouldReuseRoute(future: ActivatedRouteSnapshot, curr: ActivatedRouteSnapshot): boolean {
        return super.shouldReuseRoute(future, curr) && future.params['key'] === curr.params['key'];
    }
}
