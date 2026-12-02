import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { HatcheryCapacityView, JobResourceReport } from 'app/model/job-resource.model';
import { Observable } from 'rxjs';

@Injectable()
export class JobResourceService {
    private _http = inject(HttpClient);

    /** Answers a 404 while the job has no report yet. */
    getJobReport(projectKey: string, workflowRunID: string, jobRunID: string): Observable<JobResourceReport> {
        return this._http.get<JobResourceReport>(`/v2/project/${projectKey}/run/${workflowRunID}/job/${jobRunID}/resources`);
    }

    getHatcheriesCapacity(): Observable<Array<HatcheryCapacityView>> {
        return this._http.get<Array<HatcheryCapacityView>>('/v2/hatchery/capacity');
    }
}
