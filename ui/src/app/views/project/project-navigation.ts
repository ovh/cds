import { Params, PRIMARY_OUTLET, UrlTree } from '@angular/router';

/** A link to the project home carrying one of these is meant for the legacy home. */
export const LEGACY_HOME_QUERY_PARAMS = ['tab', 'workflow', 'run', 'node', 'wpipeline'];

/** The second segment of the url of the legacy pages of a project. */
export const LEGACY_SECTIONS = ['legacy', 'workflow', 'application', 'pipeline', 'environment'];

/** The filters of the resources page that keep a meaning from one project to another. */
const RESOURCES_SHARED_QUERY_PARAMS = ['period', 'view', 'waste', 'all'];

export interface ProjectSwitchTarget {
    commands: Array<string>;
    queryParams: Params;
}

/** Where picking another project leads from the given url, see project-navigation.md §3. */
export function projectSwitchTarget(url: UrlTree, key: string): ProjectSwitchTarget {
    const segments = (url.root.children[PRIMARY_OUTLET]?.segments ?? []).map(s => s.path);
    const section = segments[0] === 'project' ? segments[2] : undefined;
    if (section === 'legacy') {
        return { commands: ['/project', key, 'legacy'], queryParams: pick(url.queryParams, ['tab']) };
    }
    if (LEGACY_SECTIONS.includes(section)) {
        return { commands: ['/project', key, 'legacy'], queryParams: {} };
    }
    switch (section) {
        case 'run':
        case 'explore':
        case 'settings':
            return { commands: ['/project', key, section], queryParams: {} };
        case 'resources':
            return { commands: ['/project', key, section], queryParams: pick(url.queryParams, RESOURCES_SHARED_QUERY_PARAMS) };
    }
    return { commands: ['/project', key], queryParams: {} };
}

function pick(params: Params, keys: Array<string>): Params {
    const picked: Params = {};
    keys.filter(k => params[k] !== undefined).forEach(k => picked[k] = params[k]);
    return picked;
}
