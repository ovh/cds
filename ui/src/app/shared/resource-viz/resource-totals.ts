import { JobResourceAggregate, JobResourceSummary } from 'app/model/job-resource.model';

/** The keys the project table sorts on. */
export type ResourceSortKey = 'runs' | 'cpuUsed' | 'cpuRequested' | 'memoryUsed' | 'memoryRequested'
    | 'building' | 'allocated' | 'used' | 'wasted' | 'memoryReached' | 'memoryAllocated' | 'oom';

export class ResourceTotals {
    runs = 0;
    /** Seconds: the time every hour-based figure is counted over. */
    building = 0;
    allocated = 0;
    /** The part of `allocated` made by runs on the hatchery default size. */
    allocatedDefault = 0;
    used = 0;
    /** Runs with a CPU reservation only, see job-resource-report.md §3.1. */
    usedReserved = 0;
    /** Reserved and not used, by the runs whose CPU could be measured. */
    unused = 0;
    /** Byte-seconds. */
    memoryAllocated = 0;
    memoryAllocatedDefault = 0;
    memoryUnused = 0;
    oom = 0;
    /** Highest of the set, as percentiles, sizes and peaks do not add up. */
    vcpu: number = null;
    memoryRequested: number = null;
    cpuP95Max: number = null;
    memoryPeakMax: number = null;
    defaultSize = false;
    verdicts: { [verdict: string]: number } = {};

    get unusedShare(): number {
        return this.allocated > 0 ? this.unused / this.allocated : null;
    }

    get usedUnreserved(): number {
        return Math.max(0, this.used - this.usedReserved);
    }

    get memoryUnusedShare(): number {
        return this.memoryAllocated > 0 ? this.memoryUnused / this.memoryAllocated : null;
    }

    /** Byte-seconds reserved up to the peak of each run. */
    get memoryReached(): number {
        return Math.max(0, this.memoryAllocated - this.memoryUnused);
    }

    /** Compared with `allocated`, as `memoryReached` is: a run whose CPU could not be measured counts as used. */
    get cpuHoursUsed(): number {
        return this.allocated > 0 ? Math.max(0, this.allocated - this.unused) : this.used;
    }

    get allocatedRequested(): number {
        return Math.max(0, this.allocated - this.allocatedDefault);
    }

    get memoryAllocatedRequested(): number {
        return Math.max(0, this.memoryAllocated - this.memoryAllocatedDefault);
    }

    static fromSummary(s: JobResourceSummary): ResourceTotals {
        const t = new ResourceTotals();
        t.runs = s?.runs ?? 0;
        t.building = s?.building_seconds ?? 0;
        t.allocated = s?.core_seconds_allocated ?? 0;
        t.allocatedDefault = s?.core_seconds_allocated_default ?? 0;
        t.used = s?.core_seconds_used ?? 0;
        t.usedReserved = s?.core_seconds_used_reserved ?? 0;
        t.unused = s?.core_seconds_unused ?? 0;
        t.memoryAllocated = s?.memory_seconds_allocated ?? 0;
        t.memoryAllocatedDefault = s?.memory_seconds_allocated_default ?? 0;
        t.memoryUnused = s?.memory_seconds_unused ?? 0;
        t.oom = s?.oom_kills ?? 0;
        t.verdicts = { ...(s?.verdicts ?? {}) };
        return t;
    }

    add(a: JobResourceAggregate): ResourceTotals {
        this.runs += a.runs ?? 0;
        this.building += a.building_seconds ?? 0;
        this.allocated += a.core_seconds_allocated ?? 0;
        this.allocatedDefault += a.core_seconds_allocated_default ?? 0;
        this.used += a.core_seconds_used ?? 0;
        this.usedReserved += a.core_seconds_used_reserved ?? 0;
        this.unused += a.core_seconds_unused ?? 0;
        this.memoryAllocated += a.memory_seconds_allocated ?? 0;
        this.memoryAllocatedDefault += a.memory_seconds_allocated_default ?? 0;
        this.memoryUnused += a.memory_seconds_unused ?? 0;
        this.oom += a.oom_kills ?? 0;
        this.vcpu = ResourceTotals.max(this.vcpu, a.vcpu);
        this.memoryRequested = ResourceTotals.max(this.memoryRequested, a.memory);
        this.cpuP95Max = ResourceTotals.max(this.cpuP95Max, a.cpu_p95_max);
        this.memoryPeakMax = ResourceTotals.max(this.memoryPeakMax, a.memory_peak_max);
        this.defaultSize = this.defaultSize || !!a.default_size;
        Object.keys(a.verdicts ?? {}).forEach(v => this.verdicts[v] = (this.verdicts[v] ?? 0) + a.verdicts[v]);
        return this;
    }

    value(key: ResourceSortKey): number {
        switch (key) {
            case 'runs': return this.runs;
            case 'building': return this.building;
            case 'cpuUsed': return this.cpuP95Max;
            case 'cpuRequested': return this.vcpu;
            case 'memoryUsed': return this.memoryPeakMax;
            case 'memoryRequested': return this.memoryRequested;
            case 'allocated': return this.allocated;
            case 'used': return this.cpuHoursUsed;
            case 'wasted': return this.unused;
            case 'memoryReached': return this.memoryReached;
            case 'memoryAllocated': return this.memoryAllocated;
            case 'oom': return this.oom;
        }
    }

    private static max(current: number, value: number): number {
        return value === null || value === undefined ? current : Math.max(current ?? value, value);
    }
}
