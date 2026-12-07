import { ChangeDetectionStrategy, ChangeDetectorRef, Component } from '@angular/core';
import { Store } from '@ngxs/store';
import { AuthentifiedUser, AuthSummary } from 'app/model/user.model';
import { UserService } from 'app/service/user/user.service';
import { PathItem } from 'app/shared/breadcrumb/breadcrumb.component';
import { Column, ColumnType, DataTableComponent } from 'app/shared/table/data-table.component';
import { AuthenticationState } from 'app/store/authentication.state';
import { finalize } from 'rxjs/operators';

@Component({
    standalone: false,
    selector: 'app-user-list',
    templateUrl: './user.list.html',
    styleUrls: ['./user.list.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
export class UserListComponent {
    loading: boolean;
    columns: Array<Column<AuthentifiedUser>>;
    users: Array<AuthentifiedUser>;
    path: Array<PathItem>;

    constructor(
        private _userService: UserService,
        private _cd: ChangeDetectorRef,
        private _store: Store
    ) {
        const summary: AuthSummary = this._store.selectSnapshot(AuthenticationState.summary);
        // Only the user themself, or a maintainer or an admin session, can open a user
        const canOpen = (u: AuthentifiedUser) => summary && (summary.isMaintainer() || u.id === summary.user.id);
        this.columns = [
            <Column<AuthentifiedUser>>{
                type: ColumnType.ICON,
                selector: (u: AuthentifiedUser) => ({
                    title: u.ring,
                    iconTheme: 'outline',
                    iconType: u.ring === 'ADMIN' ? 'crown' : 'user'
                })
            },
            <Column<AuthentifiedUser>>{
                type: ColumnType.ROUTER_LINK,
                name: 'user_label_username',
                selector: (u: AuthentifiedUser) => ({
                    link: canOpen(u) ? `/settings/user/${u.username}` : null,
                    value: u.username
                })
            },
            <Column<AuthentifiedUser>>{
                type: ColumnType.TEXT,
                name: 'user_label_fullname',
                selector: (u: AuthentifiedUser) => u.username
            },
            <Column<AuthentifiedUser>>{
                type: ColumnType.TEXT,
                class: 'two',
                name: 'Organization',
                disabled: true,
                selector: (u: AuthentifiedUser) => u.organization
            },
            <Column<AuthentifiedUser>>{
                type: ColumnType.LABEL,
                class: 'two',
                hidden: (u: AuthentifiedUser) => !u.disabled,
                selector: (u: AuthentifiedUser) => ({
                    class: 'red',
                    value: 'user_label_disabled'
                })
            }
        ];
        this.getUsers();

        this.path = [<PathItem>{
            translate: 'common_settings'
        }, <PathItem>{
            translate: 'user_list_title',
            routerLink: ['/', 'settings', 'user']
        }];
    }

    getUsers(): void {
        this.loading = true;
        this._userService.getUsers()
            .pipe(finalize(() => {
                this.loading = false;
                this._cd.markForCheck();
            }))
            .subscribe(us => {
                this.users = us;
                const userWithOrg = this.users.map(u => !!u.organization).reduce((p, c) => p || c);
                this.columns[3].disabled = !userWithOrg;
            });
    }

    filter(rawSearch: string) {
        return DataTableComponent.filterArgsFunc(rawSearch, (search: string, u: AuthentifiedUser) =>
            u.username.toLowerCase().indexOf(search) !== -1 || u.fullname.toLowerCase().indexOf(search) !== -1
        );
    }
}
