import { ChangeDetectionStrategy, ChangeDetectorRef, Component, OnDestroy, OnInit } from '@angular/core';
import { NavigationEnd, Router } from '@angular/router';
import { Store } from '@ngxs/store';
import { APIConfig } from 'app/model/config.service';
import { Help } from 'app/model/help.model';
import { Project } from 'app/model/project.model';
import { AuthSummary } from 'app/model/user.model';
import { AuthenticationService } from 'app/service/authentication/authentication.service';
import { RouterService } from 'app/service/router/router.service';
import { AutoUnsubscribe } from 'app/shared/decorator/autoUnsubscribe';
import { SignoutCurrentUser } from 'app/store/authentication.action';
import { AuthenticationState } from 'app/store/authentication.state';
import { ConfigState } from 'app/store/config.state';
import { HelpState } from 'app/store/help.state';
import { PreferencesState } from 'app/store/preferences.state';
import { Subscription, lastValueFrom } from 'rxjs';
import { filter } from 'rxjs/operators';
import * as actionPreferences from 'app/store/preferences.action';
import { ProjectService } from 'app/service/project/project.service';
import { NzMessageService } from 'ng-zorro-antd/message';
import { ErrorUtils } from 'app/shared/error.utils';
import { V2ProjectService } from 'app/service/projectv2/project.service';
import { Bookmark, BookmarkType } from 'app/model/bookmark.model';
import { BookmarkLoad, BookmarkState } from 'app/store/bookmark.state';
import { projectSwitchTarget } from 'app/views/project/project-navigation';

@Component({
    standalone: false,
    selector: 'app-navbar',
    templateUrl: './navbar.html',
    styleUrls: ['./navbar.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
@AutoUnsubscribe()
export class NavbarComponent implements OnInit, OnDestroy {
    help: Help = new Help();
    loading = true;
    navbarSubscription: Subscription;
    authSubscription: Subscription;
    configSubscription: Subscription;
    recentView = true;
    currentAuthSummary: AuthSummary;
    themeSubscription: Subscription;
    themeModeSubscription: Subscription;
    darkActive: boolean;
    themeMode: string;
    themeIcon: string;
    readonly themeModes = [
        { value: 'auto', label: 'navbar_theme_auto', icon: 'desktop' },
        { value: 'light', label: 'navbar_theme_light', icon: 'sun' },
        { value: 'night', label: 'navbar_theme_dark', icon: 'moon' }
    ];
    readonly ringIcons = { USER: 'user', MAINTAINER: 'eye', ADMIN: 'crown' };
    readonly ringLabels = { USER: 'User', MAINTAINER: 'Maintainer', ADMIN: 'Admin' };
    // Light fills: the dark initials on them and the dark navbar around them both keep a contrast ratio above 7:1
    static readonly avatarColors = ['#91caff', '#adc6ff', '#d3adf7', '#ffadd2', '#87e8de', '#b7eb8f', '#ffe58f', '#ffbb96'];
    userDisplayName: string;
    userInitials: string;
    userColor: string;
    projectsSubscription: Subscription;
    workflowsSubscription: Subscription;
    showNotif = false;
    apiConfig: APIConfig;
    selectedProjectKey: string;
    projectSubscription: Subscription;
    projects: Array<Project> = [];
    bookmarks: Array<Bookmark> = [];
    homeActive: boolean;
    bookmarksSubscription: Subscription;

    constructor(
        private _store: Store,
        private _router: Router,
        private _routerService: RouterService,
        private _cd: ChangeDetectorRef,
        private _projectService: ProjectService,
        private _messageService: NzMessageService,
        private _v2ProjectService: V2ProjectService,
        private _authenticationService: AuthenticationService
    ) { }

    ngOnDestroy(): void { } // Should be set to use @AutoUnsubscribe with AOT

    static initials(name: string): string {
        const words = (name ?? '').split(/[\s._-]+/).filter(w => w.length > 0);
        if (words.length > 1) {
            return (words[0][0] + words[words.length - 1][0]).toUpperCase();
        }
        return (words[0] ?? '').slice(0, 2).toUpperCase();
    }

    // Same user, same colour, whatever the browser or the session.
    static avatarColor(username: string): string {
        let hash = 0;
        for (const c of username ?? '') {
            hash = (hash * 31 + c.charCodeAt(0)) >>> 0;
        }
        return NavbarComponent.avatarColors[hash % NavbarComponent.avatarColors.length];
    }

    changeTheme(mode: string) {
        this._store.dispatch(new actionPreferences.SetTheme({ theme: mode }));
    }

    ngOnInit() {
        this.authSubscription = this._store.select(AuthenticationState.summary).subscribe(s => {
            this.currentAuthSummary = s;
            this.userDisplayName = s?.user.fullname || s?.user.username;
            this.userInitials = NavbarComponent.initials(this.userDisplayName);
            this.userColor = NavbarComponent.avatarColor(s?.user.username);
            this._cd.markForCheck();

            if (s) {
                this.loadProjects();
                this._store.dispatch(new BookmarkLoad());
            }
        });

        this.configSubscription = this._store.select(ConfigState.api).subscribe(c => {
            this.apiConfig = c;
            this._cd.markForCheck();
        });

        this.themeSubscription = this._store.select(PreferencesState.theme).subscribe(t => {
            this.darkActive = t === 'night';
            this.themeIcon = this.darkActive ? 'moon' : 'sun';
            this._cd.markForCheck();
        });

        this.themeModeSubscription = this._store.select(PreferencesState.themeMode).subscribe(m => {
            this.themeMode = m;
            this._cd.markForCheck();
        });

        this.bookmarksSubscription = this._store.select(BookmarkState.state).subscribe(s => {
            this.bookmarks = s.all;
            this._cd.markForCheck();
        });

        this._store.select(HelpState.last)
            .pipe(
                filter((help) => help != null),
            )
            .subscribe(help => {
                this.help = help;
                this._cd.markForCheck();
            });

        this._router.events.pipe(
            filter(e => e instanceof NavigationEnd),
        ).forEach((e: NavigationEnd) => {
            const params = this._routerService.getRouteSnapshotParams({}, this._router.routerState.snapshot.root);
            this.selectedProjectKey = params['key'] ?? null;
            this.homeActive = e.url === '/';
            this._cd.markForCheck();
        });

        this.homeActive = this._router.routerState.snapshot.url === '/';
        this._cd.markForCheck();
    }

    async loadProjects() {
        try {
            const res = await Promise.all([
                lastValueFrom(this._projectService.getProjects()),
                lastValueFrom(this._v2ProjectService.getAll())
            ]);
            this.projects = [].concat(res[0])
                .concat(res[1].filter(pv2 => res[0].findIndex(p => p.key === pv2.key) === -1));
            this.projects.sort((a, b) => { return a.name < b.name ? -1 : 1; })
            this._cd.markForCheck();
        } catch (e: any) {
            this._messageService.error(`Unable to load projects: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
        }
    }

    navigateToProject(key: string): void {
        const target = projectSwitchTarget(this._router.parseUrl(this._router.url), key);
        this._router.navigate(target.commands, { queryParams: target.queryParams });
    }

    navigateToWorkflow(key: string, workflowName: string): void {
        this._router.navigate(['project', key, 'workflow', workflowName]);
    }

    clickLogout(): void {
        this._store.dispatch(new SignoutCurrentUser()).subscribe(() => {
            this._router.navigate(['/auth/logout']);
        });
    }

    // Validate MFA for the current session, the browser comes back with its MFA window open
    validateMFA(): void {
        this._router.navigate([`/auth/ask-signin/${this.currentAuthSummary.consumer.type}`], {
            queryParams: {
                redirect_uri: this._router.url,
                require_mfa: true
            }
        });
    }

    setRing(ring: string): void {
        if (ring === this.currentAuthSummary.ring) {
            return;
        }
        if (this.currentAuthSummary.ringNeedsSignin(ring)) {
            // Validate MFA for the current session, the browser comes back raised
            this._router.navigate([`/auth/ask-signin/${this.currentAuthSummary.consumer.type}`], {
                queryParams: {
                    redirect_uri: this._router.url,
                    require_mfa: true,
                    session_ring: ring
                }
            });
            return;
        }
        this._authenticationService.setSessionRing(ring).subscribe({
            // Reload so that every view and the websocket pick up the new ring
            next: () => window.location.reload(),
            error: (e) => {
                this._messageService.error(`Unable to switch ring: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
                this._cd.markForCheck();
            }
        });
    }

    generateBookmarkLink(b: Bookmark): Array<string> {
        const splitted = b.id.split('/');
        switch (b.type) {
            case BookmarkType.Workflow:
                const project = splitted.shift();
                return ['/project', project, 'run'];
            case BookmarkType.WorkflowLegacy:
                return ['/project', splitted[0], 'workflow', splitted[1]];
            case BookmarkType.Project:
                return ['/project', b.id];
            default:
                return [];
        }
    }

    generateBookmarkQueryParams(b: Bookmark, variant?: string): any {
        const splitted = b.id.split('/');
        switch (b.type) {
            case BookmarkType.Workflow:
                splitted.shift();
                const workflow_path = splitted.join('/');
                let params = { workflow: workflow_path };
                if (variant) {
                    params['ref'] = variant;
                }
                return params;
            default:
                return {};
        }
    }
}
