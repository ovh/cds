import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { HatcheryCapacityView } from 'app/model/job-resource.model';
import { Observable } from 'rxjs';

@Injectable()
export class JobResourceService {
    private _http = inject(HttpClient);

    getHatcheriesCapacity(): Observable<Array<HatcheryCapacityView>> {
        return this._http.get<Array<HatcheryCapacityView>>('/v2/hatchery/capacity');
    }
}
