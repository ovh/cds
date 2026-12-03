// Memory in bytes, CPU in cores, ratios between 0 and 1, see job-resource-report.md.

export enum JobResourceVerdict {
    OOM = 'oom',
    Undersized = 'undersized',
    Oversized = 'oversized',
    Fits = 'fits',
    Unknown = 'unknown'
}

export class JobResourceUsage {
    cpu_avg: number;
    cpu_p95: number;
    cpu_max: number;
    cpu_current: number;
    memory_peak: number;
    memory_current: number;
    memory_limit: number;
    oom_kills: number;
    cpu_pressure: number;
    memory_pressure: number;
}

/** A missing vCPU means no CPU limit; the host is only sent to whoever may see it. */
export class JobResourceAllocation {
    flavor_requested: string;
    flavor: string;
    vcpu: number;
    memory: number;
    disk: number;
    host: string;
    /** Neither the job nor its worker model asked for a size: the hatchery picked its default. */
    default: boolean;
}

export class JobResourceReport {
    run_job_id: string;
    workflow_run_id: string;
    project_key: string;
    vcs_server: string;
    repository: string;
    workflow_name: string;
    run_number: number;
    job_id: string;
    region: string;
    model_type: string;
    hatchery_name: string;
    flavor: string;
    created: string;
    started: string;
    ended: string;
    allocation: JobResourceAllocation;
    usage: JobResourceUsage;
    usage_updated: string;
    end_reason: string;
    core_seconds_allocated: number;
    core_seconds_used: number;
    /** Memory reserved over the building time, and the part of it above the peak; in byte-seconds. */
    memory_seconds_allocated: number;
    memory_seconds_unused: number;
    cpu_ratio: number;
    memory_ratio: number;
    /** Computed up to now on every read while the report is not finalized. */
    verdict: JobResourceVerdict;
    finalized: boolean;

    static memoryAllocated(r: JobResourceReport): number {
        return r?.allocation?.memory || r?.usage?.memory_limit || 0;
    }
}

export enum HatcheryLimit {
    Workers = 'workers',
    VCPU = 'vcpu',
    Memory = 'memory',
    Provider = 'provider'
}

/** A zero maximum means no such limit. */
export class HatcheryCapacity {
    region: string;
    model_type: string;
    workers: number;
    max_workers: number;
    vcpu: number;
    max_vcpu: number;
    memory: number;
    max_memory: number;
    limit_reached: Array<string>;
}

export class HatcheryCapacityView {
    hatchery_id: string;
    hatchery_name: string;
    capacity: HatcheryCapacity;
    updated: string;
}

export class JobResourceFormat {
    static readonly VERDICTS: { [verdict: string]: { label: string, icon: string, description: string } } = {
        [JobResourceVerdict.OOM]: {
            label: 'Out of memory',
            icon: 'close-circle',
            description: 'A process was killed for lack of memory'
        },
        [JobResourceVerdict.Undersized]: {
            label: 'Undersized',
            icon: 'warning',
            description: 'Memory peak at 90 % or more of the memory allocated, or tasks often waiting for CPU or memory'
        },
        [JobResourceVerdict.Oversized]: {
            label: 'Oversized',
            icon: 'arrow-down',
            description: 'The job would fit in half the resources allocated'
        },
        [JobResourceVerdict.Fits]: {
            label: 'Fits',
            icon: 'check-circle',
            description: 'The resources allocated match what the job uses'
        },
        [JobResourceVerdict.Unknown]: {
            label: 'Unknown',
            icon: 'question-circle',
            description: 'No usage was reported'
        }
    };

    static readonly LIMITS: { [limit: string]: string } = {
        [HatcheryLimit.Workers]: 'workers',
        [HatcheryLimit.VCPU]: 'vCPU',
        [HatcheryLimit.Memory]: 'memory',
        [HatcheryLimit.Provider]: 'provider'
    };

    static readonly END_REASONS: { [reason: string]: { label: string, icon: string } } = {
        oom_killed: { label: 'Worker killed for memory', icon: 'close-circle' },
        service_oom_killed: { label: 'A service container was killed for memory', icon: 'close-circle' },
        error: { label: 'Worker in error', icon: 'warning' }
    };

    static endReason(reason: string): { label: string, icon: string } {
        return JobResourceFormat.END_REASONS[reason] ?? { label: reason, icon: 'warning' };
    }

    static verdict(verdict: string): { label: string, icon: string, description: string } {
        return JobResourceFormat.VERDICTS[verdict] ?? JobResourceFormat.VERDICTS[JobResourceVerdict.Unknown];
    }

    static limit(limit: string): string {
        return JobResourceFormat.LIMITS[limit] ?? limit;
    }

    static bytes(value: number): string {
        if (value === null || value === undefined || isNaN(value)) {
            return '';
        }
        const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
        let v = value;
        let i = 0;
        while (Math.abs(v) >= 1024 && i < units.length - 1) {
            v /= 1024;
            i++;
        }
        return `${i === 0 ? v : v.toFixed(v < 10 ? 1 : 0)} ${units[i]}`;
    }

    static cores(value: number): string {
        if (value === null || value === undefined || isNaN(value)) {
            return '';
        }
        return value >= 10 ? value.toFixed(0) : value.toFixed(2).replace(/\.?0+$/, '');
    }

    static percent(ratio: number): string {
        if (ratio === null || ratio === undefined || isNaN(ratio)) {
            return '';
        }
        return `${Math.round(ratio * 100)} %`;
    }

    static boundedPercent(value: number, max: number): number {
        if (!max || !value) {
            return 0;
        }
        return Math.min(100, Math.max(0, (value / max) * 100));
    }

    /** Names a set of limits, `vCPU limit` or `workers and vCPU limits`. */
    static limitsLabel(limits: Array<string>): string {
        const names = (limits ?? []).map(l => JobResourceFormat.limit(l));
        if (names.length === 0) {
            return '';
        }
        if (names.length === 1) {
            return `${names[0]} limit`;
        }
        return `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]} limits`;
    }
}
