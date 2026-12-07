import { HttpClient } from '@angular/common/http';
import { Injectable } from '@angular/core';
import { FeatureEnabledResponse } from 'app/model/feature.model';
import { AuthSummary } from 'app/model/user.model';
import { Observable, of } from 'rxjs';
import { catchError, map } from 'rxjs/operators';

export enum FeatureNames {
    WorkflowRetentionPolicy = 'workflow-retention-policy',
    WorkflowRetentionMaxRuns = 'workflow-retention-maxruns',
    JobResourceReport = 'job-resource-report'
}

@Injectable()
export class FeatureService {
    constructor(
        private _http: HttpClient
    ) { }

    isEnabled(name: FeatureNames, params: { [key: string]: string; }): Observable<FeatureEnabledResponse> {
        return this._http.post<FeatureEnabledResponse>(`/feature/enabled/${name}`, params);
    }

    /** See job-resource-report.md §4.1. */
    isJobResourceReportVisible(projectKey: string, auth: AuthSummary): Observable<boolean> {
        if (auth?.isMaintainer()) {
            return of(true);
        }
        return this.isEnabled(FeatureNames.JobResourceReport, { project_key: projectKey }).pipe(
            map(f => !!f?.enabled),
            catchError(() => of(false))
        );
    }
}
