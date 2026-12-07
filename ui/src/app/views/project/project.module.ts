import { NgModule } from '@angular/core';
import { RouterModule } from '@angular/router';
import { DragDropModule } from '@angular/cdk/drag-drop';
import { SharedModule } from 'app/shared/shared.module';
import { ProjectAddComponent } from './add/project.add.component';
import { projectRouting } from './project.routing';
import { ProjectRepoManagerListComponent } from './settings/advanced/repomanager/list/project.repomanager.list.component';
import { ProjectApplicationListComponent } from './show/application/application.list.component';
import { ProjectEnvironmentListComponent } from './show/environment/environment.list.component';
import { ProjectIntegrationsComponent } from './settings/integrations/project.integrations.component';
import { ProjectKeysComponent } from './settings/keys/project.keys.component';
import { ProjectPermissionsComponent } from './show/permission/permission.component';
import { ProjectPipelinesComponent } from './show/pipeline/pipeline.list.component';
import { ProjectShowComponent } from './show/project.component';
import { ProjectVariablesComponent } from './show/variable/variable.list.component';
import { ProjectWorkflowListBlocsComponent } from './show/workflow/blocs/workflow.list.blocs.component';
import { ProjectWorkflowListLabelsComponent } from './show/workflow/labels/workflow.list.labels.component';
import { ProjectWorkflowListLinesComponent } from './show/workflow/lines/workflow.list.lines.component';
import { ProjectWorkflowListComponent } from './show/workflow/workflow.list.component';
import { ProjectComponent } from './project.component';
import { ProjectActivityBarComponent } from './activity-bar/activity-bar.component';
import { ProjectSettingsComponent } from './settings/settings.component';
import { ProjectVariableSetsComponent } from './settings/variablesets/variablesets.component';
import { ProjectVariableSetItemsComponent } from './settings/variablesets/items/variableset.item.component';
import { ProjectAdvancedComponent } from './settings/advanced/project.advanced.component';
import { ProjectRepoManagerFormComponent } from './settings/advanced/repomanager/from/project.repomanager.form.component';
import { ProjectExistsGuard, ProjectGuard, ProjectV2Guard } from './project.guard';
import { ProjectConcurrenciesComponent } from './settings/concurrency/concurrencies.components';
import { ProjectConcurrencyFormComponent } from './settings/concurrency/concurrency.form.component';
import { ProjectWebhooksComponent } from './settings/webhooks/webhooks.component';
import { ProjectRunRetentionComponent } from './settings/retention/retention.component';
import { ProjectRunRetentionReportComponent } from './settings/retention/retention.report.component';
import { ProjectV2ExploreComponent } from '../projectv2/explore/explore.component';
import { ProjectV2ExploreOverviewComponent } from '../projectv2/explore/explore-overview.component';
import { ProjectV2ExploreSidebarComponent } from '../projectv2/explore/explore-sidebar.component';
import { ProjectV2RepositoryComponent } from '../projectv2/explore/repository/repository.component';
import { ProjectV2RepositoryEntitiesComponent } from '../projectv2/explore/repository/repository-entities.component';
import { ProjectV2RepositoryEntityDetailComponent } from '../projectv2/explore/repository/repository-entity-detail.component';
import { ProjectV2RepositoryActivityComponent } from '../projectv2/explore/repository/repository-activity.component';
import { ProjectV2RepositoryAnalysesComponent } from '../projectv2/explore/repository/repository-analyses.component';
import { ProjectV2RepositorySettingsComponent } from '../projectv2/explore/repository/repository-settings.component';
import { ProjectV2RepositoryAddComponent } from '../projectv2/explore/repository-add/repository-add.component';
import { ProjectV2RunComponent } from '../projectv2/run/run.component';
import { ProjectV2ResourcesComponent } from '../projectv2/resources/resources.component';
import { ProjectV2RunListComponent } from '../projectv2/run-list/run-list.component';
import { ProjectV2RunListSidebarComponent } from '../projectv2/run-list/run-list-sidebar.component';
import { ProjectV2RunStartComponent } from '../projectv2/run-start/run-start.component';
import { RunGateInputsComponent } from '../projectv2/run-start/run-gate-inputs.component';
import { ProjectV2TriggerAnalysisComponent } from '../projectv2/explore/trigger-analysis/trigger-analysis.component';
import { RunContextsComponent } from '../projectv2/run/run-contexts.component';
import { RunTriggerComponent } from '../projectv2/run/run-trigger.component';
import { RunHookComponent } from '../projectv2/run/run-hook.component';
import { RunInfoComponent } from '../projectv2/run/run-info.component';
import { RunJobComponent } from '../projectv2/run/run-job.component';
import { RunJobResourcesComponent } from '../projectv2/run/run-job-resources.component';
import { RunResultComponent } from '../projectv2/run/run-result.component';
import { RunResultsComponent } from '../projectv2/run/run-results.component';
import { RunSourcesComponent } from '../projectv2/run/run-sources.component';
import { RunTestComponent } from '../projectv2/run/run-test.component';
import { RunTestsComponent } from '../projectv2/run/run-tests.component';
import { RunTimelineComponent } from '../projectv2/run/run-timeline.component';
import { GraphModule } from '../../../../libs/workflow-graph/src/public-api';
import { TimelineModule } from '../../../../libs/timeline/src/public-api';

@NgModule({
    declarations: [
        ProjectActivityBarComponent,
        ProjectAddComponent,
        ProjectAdvancedComponent,
        ProjectApplicationListComponent,
        ProjectComponent,
        ProjectConcurrenciesComponent,
        ProjectConcurrencyFormComponent,
        ProjectEnvironmentListComponent,
        ProjectEnvironmentListComponent,
        ProjectIntegrationsComponent,
        ProjectKeysComponent,
        ProjectPermissionsComponent,
        ProjectPipelinesComponent,
        ProjectRepoManagerFormComponent,
        ProjectRepoManagerListComponent,
        ProjectRunRetentionComponent,
        ProjectRunRetentionReportComponent,
        ProjectSettingsComponent,
        ProjectShowComponent,
        ProjectV2ExploreComponent,
        ProjectV2ExploreOverviewComponent,
        ProjectV2ExploreSidebarComponent,
        ProjectV2RepositoryComponent,
        ProjectV2RepositoryEntitiesComponent,
        ProjectV2RepositoryEntityDetailComponent,
        ProjectV2RepositoryActivityComponent,
        ProjectV2RepositoryAnalysesComponent,
        ProjectV2RepositorySettingsComponent,
        ProjectV2RepositoryAddComponent,
        ProjectV2ResourcesComponent,
        ProjectV2RunComponent,
        ProjectV2RunListComponent,
        ProjectV2RunListSidebarComponent,
        ProjectV2RunStartComponent,
        ProjectV2TriggerAnalysisComponent,
        ProjectVariablesComponent,
        ProjectVariableSetItemsComponent,
        ProjectVariableSetsComponent,
        ProjectWebhooksComponent,
        ProjectWorkflowListBlocsComponent,
        ProjectWorkflowListComponent,
        ProjectWorkflowListLabelsComponent,
        ProjectWorkflowListLinesComponent,
        RunContextsComponent,
        RunGateInputsComponent,
        RunHookComponent,
        RunInfoComponent,
        RunJobComponent,
        RunJobResourcesComponent,
        RunResultComponent,
        RunResultsComponent,
        RunSourcesComponent,
        RunTestComponent,
        RunTestsComponent,
        RunTimelineComponent,
        RunTriggerComponent
    ],

    imports: [
        SharedModule,
        RouterModule,
        DragDropModule,
        GraphModule,
        TimelineModule,
        projectRouting
    ],
    providers: [
        ProjectExistsGuard,
        ProjectGuard,
        ProjectV2Guard
    ]
})
export class ProjectModule { }
