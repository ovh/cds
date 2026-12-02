import { HttpClient, HttpParams, HttpResponse } from '@angular/common/http';
import { Injectable } from '@angular/core';
import { WorkflowNodeJobRun } from 'app/model/workflow.run.model';
import { Filter } from 'app/shared/input/input-filter.component';
import { Observable } from 'rxjs';
import { V2WorkflowRunJob } from '../../../../libs/workflow-graph/src/lib/v2.workflow.run.model';

export class V2QueueStats {
    by_status: Array<V2QueueCount>;
    by_project: Array<V2QueueCount>;
    by_hatchery: Array<V2QueueCount>;
    /** Legacy jobs have no region. */
    by_region?: Array<V2QueueCount>;
}

export class V2QueueCount {
    value: string;
    count: number;
}

/** Counts every project, not only the user's, see job-activity.md §3. */
export class QueueOverview {
    by_status: Array<V2QueueCount>;
}

@Injectable()
export class QueueService {
    constructor(private _http: HttpClient) { }

    getWorkflows(statuses: string[]): Observable<Array<WorkflowNodeJobRun>> {
        let params = new HttpParams();
        if (statuses) {
            statuses.forEach(s => {
                params = params.append('status', s);
            });
        }
        return this._http.get<Array<WorkflowNodeJobRun>>('/queue/workflows', { params });
    }

    getJobInfos(jobID: number): Observable<WorkflowNodeJobRun> {
        return this._http.get<WorkflowNodeJobRun>(`/queue/workflows/${jobID}/infos`);
    }

    getV2Jobs(filters: { [key: string]: any }, offset: number, limit: number): Observable<HttpResponse<Array<V2WorkflowRunJob>>> {
        const params = new HttpParams().appendAll({ ...filters, offset, limit });
        return this._http.get<Array<V2WorkflowRunJob>>('/v2/queue', { params, observe: 'response' });
    }

    getV2QueueFilters(): Observable<Array<Filter>> {
        return this._http.get<Array<Filter>>('/v2/queue/filter');
    }

    getV2QueueStats(): Observable<V2QueueStats> {
        return this._http.get<V2QueueStats>('/v2/queue/stats');
    }

    getOverview(): Observable<QueueOverview> {
        return this._http.get<QueueOverview>('/v2/queue/overview');
    }
}
