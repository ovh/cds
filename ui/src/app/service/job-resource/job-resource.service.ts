import { HttpClient, HttpParams } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import {
    HatcheryCapacityView,
    JobResourceProjectReport,
    JobResourceReport,
    JobResourceWaste,
    RegionCapacity
} from 'app/model/job-resource.model';
import { Observable } from 'rxjs';

@Injectable()
export class JobResourceService {
    private _http = inject(HttpClient);

    /** Answers a 404 while the job has no report yet. */
    getJobReport(projectKey: string, workflowRunID: string, jobRunID: string): Observable<JobResourceReport> {
        return this._http.get<JobResourceReport>(`/v2/project/${projectKey}/run/${workflowRunID}/job/${jobRunID}/resources`);
    }

    getProjectReport(projectKey: string, since: Date, until: Date, workflow?: string, flavor?: string, all?: boolean): Observable<JobResourceProjectReport> {
        let params = new HttpParams()
            .set('since', since.toISOString())
            .set('until', until.toISOString());
        if (workflow) {
            params = params.set('workflow', workflow);
        }
        if (flavor !== null && flavor !== undefined) {
            params = params.set('flavor', flavor);
        }
        if (all) {
            params = params.set('all', 'true');
        }
        return this._http.get<JobResourceProjectReport>(`/v2/project/${projectKey}/resources`, { params });
    }

    getRanking(since: Date, until: Date, limit: number, waste: JobResourceWaste = 'cpu'): Observable<JobResourceProjectReport> {
        let params = new HttpParams()
            .set('since', since.toISOString())
            .set('until', until.toISOString())
            .set('limit', limit);
        if (waste === 'memory') {
            params = params.set('waste', 'memory');
        }
        return this._http.get<JobResourceProjectReport>('/v2/resources', { params });
    }

    /** Computes the verdicts of a project, or of all, again in the background, see job-resource-report.md §1.5. */
    recomputeVerdicts(projectKey?: string): Observable<void> {
        let params = new HttpParams();
        if (projectKey) {
            params = params.set('project', projectKey);
        }
        return this._http.post<void>('/v2/resources/recompute', null, { params });
    }

    getHatcheriesCapacity(): Observable<Array<HatcheryCapacityView>> {
        return this._http.get<Array<HatcheryCapacityView>>('/v2/hatchery/capacity');
    }

    getRegionsCapacity(): Observable<Array<RegionCapacity>> {
        return this._http.get<Array<RegionCapacity>>('/v2/capacity');
    }
}
