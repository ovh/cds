// Memory in bytes, see job-resource-report.md.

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
    static readonly LIMITS: { [limit: string]: string } = {
        [HatcheryLimit.Workers]: 'workers',
        [HatcheryLimit.VCPU]: 'vCPU',
        [HatcheryLimit.Memory]: 'memory',
        [HatcheryLimit.Provider]: 'provider'
    };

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
