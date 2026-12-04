import { DefaultUrlSerializer } from '@angular/router';
import { projectSwitchTarget } from './project-navigation';

const target = (url: string) => projectSwitchTarget(new DefaultUrlSerializer().parse(url), 'NEW');

describe('projectSwitchTarget', () => {
    it('keeps the section of the project, without its project specific filters', () => {
        expect(target('/project/OLD/run?workflow=github/org/repo/deploy')).toEqual({ commands: ['/project', 'NEW', 'run'], queryParams: {} });
        expect(target('/project/OLD/run/run-1')).toEqual({ commands: ['/project', 'NEW', 'run'], queryParams: {} });
        expect(target('/project/OLD/explore/vcs/github/repository/org%2Frepo/workflow/deploy?ref=main'))
            .toEqual({ commands: ['/project', 'NEW', 'explore'], queryParams: {} });
        expect(target('/project/OLD/settings')).toEqual({ commands: ['/project', 'NEW', 'settings'], queryParams: {} });
    });

    it('keeps the filters of the resources page that apply to any project', () => {
        expect(target('/project/OLD/resources?period=30d&workflow=github/org/repo/deploy&view=hours&flavor=large'))
            .toEqual({ commands: ['/project', 'NEW', 'resources'], queryParams: { period: '30d', view: 'hours' } });
    });

    it('leads every legacy page to the legacy home', () => {
        expect(target('/project/OLD/legacy?tab=applications')).toEqual({ commands: ['/project', 'NEW', 'legacy'], queryParams: { tab: 'applications' } });
        expect(target('/project/OLD/workflow/build/run/12')).toEqual({ commands: ['/project', 'NEW', 'legacy'], queryParams: {} });
        expect(target('/project/OLD/application/api?tab=keys')).toEqual({ commands: ['/project', 'NEW', 'legacy'], queryParams: {} });
    });

    it('opens the project home from anywhere else', () => {
        expect(target('/project/OLD')).toEqual({ commands: ['/project', 'NEW'], queryParams: {} });
        expect(target('/settings/queue')).toEqual({ commands: ['/project', 'NEW'], queryParams: {} });
        expect(target('/')).toEqual({ commands: ['/project', 'NEW'], queryParams: {} });
    });
});
