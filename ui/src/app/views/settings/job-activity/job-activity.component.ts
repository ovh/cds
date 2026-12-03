import { HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectionStrategy, ChangeDetectorRef, Component, inject, OnDestroy, OnInit, ViewChild } from '@angular/core';
import { QueueOverview, QueueService } from 'app/service/queue/queue.service';
import { PathItem } from 'app/shared/breadcrumb/breadcrumb.component';
import { AutoUnsubscribe } from 'app/shared/decorator/autoUnsubscribe';
import { ErrorUtils } from 'app/shared/error.utils';
import { NzMessageService } from 'ng-zorro-antd/message';
import { interval, lastValueFrom, Subscription } from 'rxjs';
import { QueueCapacityComponent } from '../queue/queue-capacity.component';

/** See job-activity.md. */
@Component({
    standalone: false,
    selector: 'app-job-activity',
    templateUrl: './job-activity.html',
    styleUrls: ['./job-activity.scss'],
    changeDetection: ChangeDetectionStrategy.OnPush
})
@AutoUnsubscribe()
export class JobActivityComponent implements OnInit, OnDestroy {
    static readonly REFRESH_DELAY = 30000;

    path: Array<PathItem> = [<PathItem>{ translate: 'common_settings' }, <PathItem>{ text: 'Job activity' }];

    overview: QueueOverview = null;
    forbidden = false;
    loading = false;
    refreshSubscription: Subscription;

    @ViewChild(QueueCapacityComponent) capacity: QueueCapacityComponent;

    private request = 0;
    private applied = 0;
    private failing = false;

    private _cd = inject(ChangeDetectorRef);
    private _messageService = inject(NzMessageService);
    private _queueService = inject(QueueService);

    ngOnDestroy(): void { } // Should be set to use @AutoUnsubscribe with AOT

    ngOnInit(): void {
        // The capacity block loads itself when it is created.
        this.loadOverview();
        this.refreshSubscription = interval(JobActivityComponent.REFRESH_DELAY).subscribe(() => this.refresh());
    }

    refresh(): void {
        if (this.forbidden) {
            return;
        }
        this.capacity?.load();
        this.loadOverview();
    }

    /** A response older than the one displayed is dropped; a failure is told once until a read succeeds. */
    async loadOverview() {
        const request = ++this.request;
        this.loading = true;
        this._cd.markForCheck();
        try {
            const overview = await lastValueFrom(this._queueService.getOverview());
            if (request < this.applied) {
                return;
            }
            this.applied = request;
            this.overview = overview;
            this.failing = false;
        } catch (e) {
            if (request < this.applied) {
                return;
            }
            // 403: the API configuration does not open the overview to this user.
            if (e instanceof HttpErrorResponse && e.status === 403) {
                this.forbidden = true;
            } else if (!this.failing) {
                this.failing = true;
                this._messageService.error(`Unable to get the overview of CDS: ${ErrorUtils.print(e)}`, { nzDuration: 2000 });
            }
        } finally {
            if (request === this.request) {
                this.loading = false;
            }
            this._cd.markForCheck();
        }
    }
}
