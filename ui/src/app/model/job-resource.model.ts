// Memory in bytes, CPU in cores, ratios between 0 and 1, see job-resource-report.md.

export type JobResourceWaste = 'cpu' | 'memory';

export enum JobResourceVerdict {
    OOM = 'oom',
    Undersized = 'undersized',
    Oversized = 'oversized',
    Fits = 'fits',
    Unknown = 'unknown'
}

export const JobResourceVerdicts: Array<JobResourceVerdict> = [
    JobResourceVerdict.OOM,
    JobResourceVerdict.Undersized,
    JobResourceVerdict.Oversized,
    JobResourceVerdict.Fits,
    JobResourceVerdict.Unknown
];

export class JobResourcePeriod {
    key: string;
    label: string;
    hours: number;
}

export const JobResourcePeriods: Array<JobResourcePeriod> = [
    { key: '24h', label: '24 hours', hours: 24 },
    { key: '7d', label: '7 days', hours: 24 * 7 },
    { key: '30d', label: '30 days', hours: 24 * 30 }
];

/** Mirrors the limit of the job and flavor pairs listed by the API for a project. */
export const JobResourceListLimit = 1000;

/** Colours are validated as neighbours in this order, see _resource-viz.scss. */
export const JobResourceVerdictsBarOrder: Array<JobResourceVerdict> = [
    JobResourceVerdict.Fits,
    JobResourceVerdict.Oversized,
    JobResourceVerdict.Undersized,
    JobResourceVerdict.OOM,
    JobResourceVerdict.Unknown
];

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

export class JobResourceAggregate {
    project_key: string;
    vcs_server: string;
    repository: string;
    workflow_name: string;
    job_id: string;
    flavor: string;
    runs: number;
    core_seconds_allocated: number;
    core_seconds_used: number;
    /** Used by the runs with a CPU reservation only. */
    core_seconds_used_reserved: number;
    /** Reserved and not used, by the runs whose CPU could be measured. */
    core_seconds_unused: number;
    memory_seconds_allocated: number;
    memory_seconds_unused: number;
    /** Building time of the runs, which every core-second and byte-second is counted over. */
    building_seconds: number;
    memory_ratio_p95: number;
    oom_kills: number;
    verdicts: { [verdict: string]: number };
    /** The part of the reservation made by runs on the hatchery default size. */
    core_seconds_allocated_default: number;
    memory_seconds_allocated_default: number;
    /** Size requested and highest usage over the runs, absent when never known or measured. */
    vcpu?: number;
    memory?: number;
    cpu_p95_max?: number;
    memory_peak_max?: number;
    /** Some run used the hatchery default size. */
    default_size: boolean;
}

export class JobResourceSummary {
    runs: number;
    core_seconds_allocated: number;
    core_seconds_used: number;
    /** Used by the runs with a CPU reservation only. */
    core_seconds_used_reserved: number;
    /** Reserved and not used, by the runs whose CPU could be measured. */
    core_seconds_unused: number;
    memory_seconds_allocated: number;
    memory_seconds_unused: number;
    /** Building time of the runs, which every core-second and byte-second is counted over. */
    building_seconds: number;
    oom_kills: number;
    verdicts: { [verdict: string]: number };
    /** The part of the reservation made by runs on the hatchery default size. */
    core_seconds_allocated_default: number;
    memory_seconds_allocated_default: number;
}

/**
 * For a project, `jobs` only holds the pairs with findings unless all were asked for, `hidden` counts the others.
 * The ranking across projects lists every pair up to its limit.
 */
export class JobResourceProjectReport {
    summary: JobResourceSummary;
    jobs: Array<JobResourceAggregate>;
    hidden: number;
    truncated?: number;
}

export enum HatcheryLimit {
    Workers = 'workers',
    VCPU = 'vcpu',
    Memory = 'memory',
    Provider = 'provider',
    Containers = 'containers'
}

export enum HatcheryCapacityGroupedBy {
    Engine = 'engine',
    Flavor = 'flavor'
}

/** What the groups of a hatchery capacity count, see job-resource-report.md §2. */
export enum HatcheryCapacityKind {
    Worker = 'worker',
    Service = 'service',
    Stopped = 'stopped',
    Provisioned = 'provisioned',
    Error = 'error'
}

/** A docker engine or a flavor; a zero maximum means no limit of its own. */
export class HatcheryCapacityGroup {
    name: string;
    max: number;
    vcpu: number;
    memory: number;
    counts: { [kind: string]: number };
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
    containers: number;
    max_containers: number;
    grouped_by: string;
    groups: Array<HatcheryCapacityGroup>;
}

export class HatcheryCapacityView {
    hatchery_id: string;
    hatchery_name: string;
    capacity: HatcheryCapacity;
    updated: string;
    jobs: Array<JobResourceReport>;
}

/** A zero maximum means unlimited. */
export class RegionCapacity {
    region: string;
    model_type: string;
    workers: number;
    max_workers: number;
    vcpu: number;
    max_vcpu: number;
    limit_reached: Array<string>;
    efficiency: number;
    jobs_waiting: number;
    /** Hatcheries reporting a capacity: none when only jobs waiting make the type known. */
    hatcheries: number;
}

export class JobResourceFormat {
    static readonly GIB = 1024 * 1024 * 1024;

    static readonly VERDICTS: { [verdict: string]: { label: string, icon: string, description: string } } = {
        [JobResourceVerdict.OOM]: {
            label: 'Out of memory',
            icon: 'close-circle',
            description: 'A process was killed for lack of memory'
        },
        [JobResourceVerdict.Undersized]: {
            label: 'Undersized',
            icon: 'warning',
            description: 'Memory peak at 90 % or more of the memory allocated, or tasks often stalled on memory; never for the default size of the hatchery'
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
        [HatcheryLimit.Provider]: 'provider',
        [HatcheryLimit.Containers]: 'containers'
    };

    /** In the order they are drawn. */
    static readonly CAPACITY_KINDS: Array<{ kind: string, one: string, many: string }> = [
        { kind: HatcheryCapacityKind.Worker, one: 'worker', many: 'workers' },
        { kind: HatcheryCapacityKind.Service, one: 'service', many: 'services' },
        { kind: HatcheryCapacityKind.Stopped, one: 'stopped', many: 'stopped' },
        { kind: HatcheryCapacityKind.Provisioned, one: 'provisioned', many: 'provisioned' },
        { kind: HatcheryCapacityKind.Error, one: 'in error', many: 'in error' }
    ];

    static readonly END_REASONS: { [reason: string]: { label: string, icon: string } } = {
        oom_killed: { label: 'Worker killed for memory', icon: 'close-circle' },
        service_oom_killed: { label: 'A service container was killed for memory', icon: 'close-circle' },
        error: { label: 'Worker in error', icon: 'warning' }
    };

    /** A job without a flavor ran in a container, see job-resource-report.md §3.1. */
    static flavor(flavor: string): string {
        return flavor || 'container';
    }

    /** What the API filters a workflow on, `<vcs_server>/<repository>/<workflow_name>`. */
    static workflowPath(a: { vcs_server: string, repository: string, workflow_name: string }): string {
        return `${a.vcs_server}/${a.repository}/${a.workflow_name}`;
    }

    /** Named by the workflow, with its repository where two would read the same. */
    static workflowOptions(paths: Array<string>): Array<{ value: string, label: string }> {
        const parts = paths.map(path => {
            const first = path.indexOf('/');
            const last = path.lastIndexOf('/');
            return { path, name: path.substring(last + 1), repository: path.substring(first + 1, last) };
        });
        const named = new Map<string, number>();
        parts.forEach(p => named.set(p.name, (named.get(p.name) ?? 0) + 1));
        return parts
            .map(p => ({ value: p.path, label: named.get(p.name) > 1 ? `${p.name} (${p.repository})` : p.name }))
            .sort((a, b) => a.label.localeCompare(b.label));
    }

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

    static runs(count: number): string {
        return `${count} run${count === 1 ? '' : 's'}`;
    }

    static duration(seconds: number): string {
        if (seconds === null || seconds === undefined || isNaN(seconds)) {
            return '';
        }
        const s = Math.round(seconds);
        if (s < 60) {
            return `${s} s`;
        }
        const m = Math.round(s / 60);
        if (m < 60) {
            return `${m} min`;
        }
        const h = Math.floor(m / 60);
        if (h < 24) {
            return m % 60 ? `${h} h ${m % 60} min` : `${h} h`;
        }
        const d = Math.floor(h / 24);
        return h % 24 ? `${d} d ${h % 24} h` : `${d} d`;
    }

    static coreHours(coreSeconds: number): string {
        if (coreSeconds === null || coreSeconds === undefined || isNaN(coreSeconds)) {
            return '';
        }
        const hours = coreSeconds / 3600;
        return hours >= 10 ? hours.toFixed(0) : hours.toFixed(2);
    }

    static gibHours(byteSeconds: number): string {
        if (byteSeconds === null || byteSeconds === undefined || isNaN(byteSeconds)) {
            return '';
        }
        const hours = byteSeconds / JobResourceFormat.GIB / 3600;
        return hours >= 10 ? hours.toFixed(0) : hours.toFixed(2);
    }

    /** Whether some core-seconds left unused show as more than 0.00 core-hours. */
    static hasWaste(coreSeconds: number): boolean {
        return coreSeconds >= 0.005 * 3600;
    }

    /** Whether some byte-seconds never reached show as more than 0.00 GiB-hours. */
    static hasMemoryWaste(byteSeconds: number): boolean {
        return byteSeconds >= 0.005 * 3600 * JobResourceFormat.GIB;
    }

    static verdictShares(verdicts: { [verdict: string]: number }): Array<{ verdict: string, share: string }> {
        const counts = verdicts ?? {};
        const total = Object.keys(counts).reduce((n, v) => n + counts[v], 0);
        if (total === 0) {
            return [];
        }
        return JobResourceVerdicts
            .filter(v => counts[v] > 0)
            .map(v => ({ verdict: v, share: JobResourceFormat.percent(counts[v] / total) }));
    }

    /** Ties go to the most severe verdict, the first one in JobResourceVerdicts. */
    static dominantVerdict(verdicts: { [verdict: string]: number }): { verdict: string, share: string } {
        const counts = verdicts ?? {};
        const total = Object.keys(counts).reduce((n, v) => n + counts[v], 0);
        if (total === 0) {
            return null;
        }
        const verdict = JobResourceVerdicts.reduce((best, v) => (counts[v] ?? 0) > (counts[best] ?? 0) ? v : best);
        return { verdict, share: JobResourceFormat.percent(counts[verdict] / total) };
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
