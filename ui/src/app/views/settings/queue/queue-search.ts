import { FilterText } from 'app/shared/input/input-filter.component';

export class QueueJobDetail {
    key: string;
    value: string;
    /** Displayed instead of the value, which stays what is searched on. */
    display?: string;
    /** Makes the value a link narrowing the search. */
    filterKey?: string;

    /** Leaves out the empty values, then the groups left empty, see job-queue.md §1.4. */
    static groups(groups: Array<Array<QueueJobDetail>>): Array<Array<QueueJobDetail>> {
        return groups.map(g => g.filter(d => !!d.value)).filter(g => g.length > 0);
    }
}

/** The prefix lets the searches of both queues share the URL, see job-queue.md §2.6. */
export class QueueSearch {
    readonly text: string;
    readonly prefix: string;
    readonly filters: { [key: string]: Array<string> };
    readonly queryWords: Array<string>;

    constructor(text: string = '', prefix: string = '') {
        this.text = text;
        this.prefix = prefix;
        const parsed = FilterText.parse(text, { skipEmptyValues: true });
        this.filters = parsed.filters;
        this.queryWords = parsed.query.map(w => w.toLowerCase());
    }

    values(key: string): Array<string> {
        return this.filters[key] ?? [];
    }

    paramsWithoutStatus(): { [key: string]: any } {
        const params = FilterText.toSearchParams(this.text);
        delete params['status'];
        return params;
    }

    queryParams(): { [key: string]: any } {
        return this.prefixed(FilterText.toQueryParams(this.text));
    }

    /** Meant to be merged into the URL, leaving the params of the other queue alone. */
    paramsWith(key: string, value: string): { [key: string]: any } {
        const params = FilterText.toQueryParams(this.text);
        params[key] = value;
        return this.prefixed(params);
    }

    /** Adds the value to those of the key, or removes it when there, keeping the rest of the search. */
    paramsToggling(key: string, value: string): { [key: string]: any } {
        const params = FilterText.toQueryParams(this.text);
        const values = this.values(key);
        const next = values.indexOf(value) === -1 ? [...values, value] : values.filter(v => v !== value);
        // null drops the param from the merged URL.
        params[key] = next.length === 0 ? null : (next.length === 1 ? next[0] : next);
        return this.prefixed(params);
    }

    private prefixed(params: { [key: string]: any }): { [key: string]: any } {
        const prefixed: { [key: string]: any } = {};
        Object.keys(params).forEach(key => { prefixed[this.prefix + key] = params[key]; });
        return prefixed;
    }

    /** A key absent from `values` is ignored, a key given no value never matches. */
    matches(values: { [key: string]: Array<string> }, searchable: Array<string>): boolean {
        for (const key of Object.keys(this.filters)) {
            if (values[key] === undefined) {
                continue;
            }
            if (!values[key].some(v => v && this.filters[key].indexOf(v) !== -1)) {
                return false;
            }
        }
        if (this.queryWords.length > 0) {
            const text = searchable.filter(v => !!v).join(' ').toLowerCase();
            return this.queryWords.every(w => text.indexOf(w) !== -1);
        }
        return true;
    }
}
