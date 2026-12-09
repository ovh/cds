package api

import (
	"net/http"

	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
)

type HandlerScope []sdk.AuthConsumerScope

// Scope set for handler.
func Scope(s sdk.AuthConsumerScope) HandlerScope {
	return HandlerScope{s}
}

// Scopes set for handler. One should match consumer scopes.
func Scopes(s ...sdk.AuthConsumerScope) HandlerScope {
	return HandlerScope(s)
}

var ScopeNone = func() HandlerScope { return []sdk.AuthConsumerScope{} }

// InitRouter initializes the router and all the routes
func (api *API) InitRouter() {
	api.Router.URL = api.Config.URL.API
	api.Router.SetHeaderFunc = service.DefaultHeaders
	api.Router.Middlewares = append(api.Router.Middlewares, api.tracingMiddleware, api.jwtMiddleware)
	api.Router.DefaultAuthMiddleware = api.authMiddleware
	api.Router.PostAuthMiddlewares = append(api.Router.PostAuthMiddlewares, api.xsrfMiddleware, api.maintenanceMiddleware)
	api.Router.PostMiddlewares = append(api.Router.PostMiddlewares, service.TracingPostMiddleware)
	api.Router.EnforceScopes = true

	// https://pkg.go.dev/github.com/gorilla/mux#Router.UseEncodedPath
	api.Router.Mux.UseEncodedPath()
	r := api.Router

	// Auth
	r.Handle("/auth/driver", ScopeNone(), r.GET(api.getAuthDriversHandler, service.OverrideAuth(service.NoAuthMiddleware)))
	r.Handle("/auth/me", Scope(sdk.AuthConsumerScopeUser), r.GET(api.getAuthMe))
	r.Handle("/auth/me/ring", Scope(sdk.AuthConsumerScopeUser), r.PUT(api.putAuthMeRingHandler))
	r.Handle("/auth/scope", ScopeNone(), r.GET(api.getAuthScopesHandler, service.OverrideAuth(service.NoAuthMiddleware)))
	r.Handle("/auth/consumer/local/signup", ScopeNone(), r.POST(api.postAuthLocalSignupHandler, service.OverrideAuth(service.NoAuthMiddleware)))
	r.Handle("/auth/consumer/local/signin", ScopeNone(), r.POST(api.postAuthLocalSigninHandler, service.OverrideAuth(service.NoAuthMiddleware), MaintenanceAware()))
	r.Handle("/auth/consumer/local/verify", ScopeNone(), r.POST(api.postAuthLocalVerifyHandler, service.OverrideAuth(service.NoAuthMiddleware)))
	r.Handle("/auth/consumer/local/askReset", ScopeNone(), r.POST(api.postAuthLocalAskResetHandler, service.OverrideAuth(service.NoAuthMiddleware), MaintenanceAware()))
	r.Handle("/auth/consumer/local/reset", ScopeNone(), r.POST(api.postAuthLocalResetHandler, service.OverrideAuth(service.NoAuthMiddleware), MaintenanceAware()))
	r.Handle("/auth/consumer/builtin/signin", ScopeNone(), r.POST(api.postAuthBuiltinSigninHandler, service.OverrideAuth(service.NoAuthMiddleware), MaintenanceAware()))
	r.Handle("/auth/consumer/worker/signin", ScopeNone(), r.POST(api.postRegisterWorkerHandler, service.OverrideAuth(service.NoAuthMiddleware), MaintenanceAware()))
	r.Handle("/auth/consumer/worker/signout", ScopeNone(), r.POST(api.postUnregisterWorkerHandler, MaintenanceAware()))
	r.Handle("/auth/consumer/{consumerType}/askSignin", ScopeNone(), r.GET(api.getAuthAskSigninHandler, service.OverrideAuth(service.NoAuthMiddleware)))
	r.Handle("/auth/consumer/{consumerType}/signin", Scope(sdk.AuthConsumerScopeAccessToken), r.POST(api.postAuthSigninHandler, service.OverrideAuth(api.authOptionalMiddleware), MaintenanceAware()))
	r.Handle("/auth/consumer/{consumerType}/detach", Scope(sdk.AuthConsumerScopeAccessToken), r.POST(api.postAuthDetachHandler))
	r.Handle("/auth/consumer/signout", ScopeNone(), r.POST(api.postAuthSignoutHandler))
	r.Handle("/auth/session/{sessionID}", Scope(sdk.AuthConsumerScopeService), r.GET(api.getAuthSession))

	// Action
	r.Handle("/action", Scope(sdk.AuthConsumerScopeAction), r.GET(api.getActionsHandler), r.POST(api.postActionHandler))
	r.Handle("/action/import", Scope(sdk.AuthConsumerScopeAction), r.POST(api.importActionHandler))
	r.Handle("/action/{permGroupName}/{permActionName}", Scope(sdk.AuthConsumerScopeAction), r.GET(api.getActionHandler), r.PUT(api.putActionHandler), r.DELETE(api.deleteActionHandler))
	r.Handle("/action/{permGroupName}/{permActionName}/usage", Scope(sdk.AuthConsumerScopeAction), r.GET(api.getActionUsageHandler))
	r.Handle("/action/{permGroupName}/{permActionName}/export", Scope(sdk.AuthConsumerScopeAction), r.GET(api.getActionExportHandler))
	r.Handle("/action/{permGroupName}/{permActionName}/audit", Scope(sdk.AuthConsumerScopeAction), r.GET(api.getActionAuditHandler))
	r.Handle("/action/{permGroupName}/{permActionName}/audit/{auditID}/rollback", Scope(sdk.AuthConsumerScopeAction), r.POST(api.postActionAuditRollbackHandler))
	r.Handle("/action/requirement", Scope(sdk.AuthConsumerScopeAction), r.GET(api.getActionsRequirements, service.OverrideAuth(service.NoAuthMiddleware)))
	r.Handle("/project/{permProjectKey}/action", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getActionsForProjectHandler))
	r.Handle("/group/{permGroupName}/action", Scope(sdk.AuthConsumerScopeGroup), r.GET(api.getActionsForGroupHandler))
	r.Handle("/actionBuiltin", ScopeNone(), r.GET(api.getActionsBuiltinHandler))
	r.Handle("/actionBuiltin/{permActionBuiltinName}", ScopeNone(), r.GET(api.getActionBuiltinHandler))
	r.Handle("/actionBuiltin/{permActionBuiltinName}/usage", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getActionBuiltinUsageHandler))

	// Admin
	r.Handle("/admin/maintenance", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postMaintenanceHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/cds/migration", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminMigrationsHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/cds/migration/{id}/cancel", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postAdminMigrationCancelHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/cds/migration/{id}/todo", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postAdminMigrationTodoHandler, service.OverrideAuth(api.authAdminMiddleware)))

	r.Handle("/admin/debug/profiles", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getDebugProfilesHandler, service.OverrideAuth(api.authMaintainerMiddleware)))
	r.Handle("/admin/debug/goroutines", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getDebugGoroutinesHandler, service.OverrideAuth(api.authMaintainerMiddleware)))
	r.Handle("/admin/debug/trace", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.getTraceHandler, service.OverrideAuth(api.authAdminMiddleware)), r.GET(api.getTraceHandler, service.OverrideAuth(api.authMaintainerMiddleware)))
	r.Handle("/admin/debug/cpu", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.getCPUProfileHandler, service.OverrideAuth(api.authAdminMiddleware)), r.GET(api.getCPUProfileHandler, service.OverrideAuth(api.authMaintainerMiddleware)))
	r.Handle("/admin/debug/{name}", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.getProfileHandler, service.OverrideAuth(api.authAdminMiddleware)), r.GET(api.getProfileHandler, service.OverrideAuth(api.authMaintainerMiddleware)))

	r.Handle("/admin/user", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminUsersHandler, service.OverrideAuth(api.authAdminMiddleware)), r.POST(api.postUserHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/user/{permUsername}/contact", Scope(sdk.AuthConsumerScopeAdmin), r.PUT(api.putAdminUserContactHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/user/{permUsername}/link", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postUserLinkHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/user/{permUsername}/link/{consumerType}", Scope(sdk.AuthConsumerScopeAdmin), r.DELETE(api.deleteUserLinkHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/user/{permUsername}/auth/consumer", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postAdminConsumerByUserHandler, service.OverrideAuth(api.authAdminMiddleware)))

	r.Handle("/admin/plugin", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postGRPCluginHandler, service.OverrideAuth(api.authAdminMiddleware)), r.GET(api.getAllGRPCluginHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/plugin/{name}", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getGRPCluginHandler, service.OverrideAuth(api.authAdminMiddleware)), r.PUT(api.putGRPCluginHandler, service.OverrideAuth(api.authAdminMiddleware)), r.DELETE(api.deleteGRPCluginHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/plugin/{name}/binary", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postGRPCluginBinaryHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/plugin/{name}/binary/{os}/{arch}", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getGRPCluginBinaryHandler, service.OverrideAuth(service.NoAuthMiddleware)), r.DELETE(api.deleteGRPCluginBinaryHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/plugin/{name}/binary/{os}/{arch}/infos", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getGRPCluginBinaryInfosHandler))

	// Admin service
	r.Handle("/admin/service/{name}", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminServiceHandler, service.OverrideAuth(api.authMaintainerMiddleware)), r.DELETE(api.deleteAdminServiceHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/services", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminServicesHandler, service.OverrideAuth(api.authMaintainerMiddleware)))
	r.Handle("/admin/services/call", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminServiceCallHandler, service.OverrideAuth(api.authMaintainerMiddleware)), r.POST(api.postAdminServiceCallHandler, service.OverrideAuth(api.authAdminMiddleware)), r.PUT(api.putAdminServiceCallHandler, service.OverrideAuth(api.authAdminMiddleware)), r.DELETE(api.deleteAdminServiceCallHandler, service.OverrideAuth(api.authAdminMiddleware)))

	// Admin log coverage
	r.Handle("/admin/logs/coverage", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminLogCoverageHandler, service.OverrideAuth(api.authMaintainerMiddleware)))

	// Admin database
	r.Handle("/admin/database/migration", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminDatabaseMigrationHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/database/migration/delete/{id}", Scope(sdk.AuthConsumerScopeAdmin), r.DELETE(api.deleteAdminDatabaseMigrationHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/database/migration/unlock/{id}", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postAdminDatabaseMigrationUnlockHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/database/entity", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminDatabaseEntityList, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/database/entity/{entity}", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminDatabaseEntity, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/database/entity/{entity}/info", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postAdminDatabaseEntityInfo, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/database/entity/{entity}/roll", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postAdminDatabaseEntityRoll, service.OverrideAuth(api.authAdminMiddleware)))

	// Organization
	r.Handle("/admin/organization", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminOrganizationsHandler, service.OverrideAuth(api.authAdminMiddleware)), r.POST(api.postAdminOrganizationHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/organization/{organizationIdentifier}", Scope(sdk.AuthConsumerScopeAdmin), r.DELETE(api.deleteAdminOrganizationsHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/organization/{organizationIdentifier}/migrate-user", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postOrganizationMigrateUserHandler, service.OverrideAuth(api.authAdminMiddleware)))

	// Admin group
	r.Handle("/admin/group", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postAdminGroupHandler, service.OverrideAuth(api.authAdminMiddleware)))

	// Admin variable set
	r.Handle("/admin/project/{projectKey}/variableset/{variableSetName}/copy", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postAdminCopyProjectVariableSetHandler, service.OverrideAuth(api.authAdminMiddleware)))

	// Admin project PGP keys email
	r.Handle("/admin/keys/pgp/email", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postAdminUpdatePGPKeysEmailHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/keys/pgp/email/outdated", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminOutdatedPGPKeysEmailHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/project/{projectKey}/keys/{keyName}/email", Scope(sdk.AuthConsumerScopeAdmin), r.POST(api.postAdminUpdateProjectPGPKeyEmailHandler, service.OverrideAuth(api.authAdminMiddleware)))

	// Feature flipping
	r.Handle("/admin/features", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminFeatureFlipping, service.OverrideAuth(api.authAdminMiddleware)), r.POST(api.postAdminFeatureFlipping, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/admin/features/{name}", Scope(sdk.AuthConsumerScopeAdmin), r.GET(api.getAdminFeatureFlippingByName, service.OverrideAuth(api.authAdminMiddleware)), r.PUT(api.putAdminFeatureFlipping, service.OverrideAuth(api.authAdminMiddleware)), r.DELETE(api.deleteAdminFeatureFlipping, service.OverrideAuth(api.authAdminMiddleware)))

	// Download file
	r.Handle("/download", ScopeNone(), r.GET(api.downloadsHandler))
	r.Handle("/download/plugin/{name}/binary/{os}/{arch}", ScopeNone(), r.GET(api.getGRPCluginBinaryHandler, service.OverrideAuth(service.NoAuthMiddleware)))
	r.Handle("/download/plugin/{name}/binary/{os}/{arch}/infos", ScopeNone(), r.GET(api.getGRPCluginBinaryInfosHandler))
	r.HandlePrefix("/download/", ScopeNone(), r.GET(api.downloadHandler, service.OverrideAuth(service.NoAuthMiddleware)))

	// feature
	r.Handle("/feature/enabled/{name}", ScopeNone(), r.POST(api.isFeatureEnabledHandler))

	// Group
	r.Handle("/group", Scope(sdk.AuthConsumerScopeGroup), r.GET(api.getGroupsHandler), r.POST(api.postGroupHandler))
	r.Handle("/group/{permGroupName}", Scope(sdk.AuthConsumerScopeGroup), r.GET(api.getGroupHandler), r.PUT(api.putGroupHandler), r.DELETE(api.deleteGroupHandler))
	r.Handle("/group/{permGroupName}/user", Scope(sdk.AuthConsumerScopeGroup), r.POST(api.postGroupUserHandler))
	r.Handle("/group/{permGroupName}/user/{username}", Scope(sdk.AuthConsumerScopeGroup), r.PUT(api.putGroupUserHandler), r.DELETE(api.deleteGroupUserHandler))
	r.Handle("/group/{permGroupName}/project", Scope(sdk.AuthConsumerScopeGroup), r.GET(api.getProjectGroupHandler))

	// Hooks
	r.Handle("/hook/{uuid}/workflow/{workflowID}/vcsevent/{vcsServer}", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getHookPollingVCSEvents))

	// Integration
	r.Handle("/integration/models", ScopeNone(), r.GET(api.getIntegrationModelsHandler), r.POST(api.postIntegrationModelHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/integration/models/{name}", ScopeNone(), r.GET(api.getIntegrationModelHandler), r.PUT(api.putIntegrationModelHandler, service.OverrideAuth(api.authAdminMiddleware)), r.DELETE(api.deleteIntegrationModelHandler, service.OverrideAuth(api.authAdminMiddleware)))

	// Overall health
	r.Handle("/mon/status", ScopeNone(), r.GET(api.statusHandler, service.OverrideAuth(api.authOptionalMiddleware)))
	r.Handle("/mon/version", ScopeNone(), r.GET(service.VersionHandler, service.OverrideAuth(service.NoAuthMiddleware)))
	r.Handle("/mon/db/migrate", ScopeNone(), r.GET(api.getMonDBStatusMigrateHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/mon/metrics", ScopeNone(), r.GET(service.GetPrometheustMetricsHandler(api), service.OverrideAuth(service.NoAuthMiddleware)))
	r.Handle("/mon/metrics/all", ScopeNone(), r.GET(service.GetMetricsHandler, service.OverrideAuth(service.NoAuthMiddleware)))
	r.HandlePrefix("/mon/metrics/detail/", ScopeNone(), r.GET(service.GetMetricHandler("/mon/metrics/detail/"), service.OverrideAuth(service.NoAuthMiddleware)))

	r.Handle("/help", ScopeNone(), r.GET(api.getHelpHandler, service.OverrideAuth(service.NoAuthMiddleware)))

	r.Handle("/ui/project/{permProjectKey}/application/{applicationName}/overview", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getApplicationOverviewHandler))

	// Import As Code
	r.Handle("/import/{permProjectKey}", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postImportAsCodeHandler))
	r.Handle("/import/{permProjectKey}/{uuid}/perform", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postPerformImportAsCodeHandler))

	// Bookmarks
	r.Handle("/bookmark", Scope(sdk.AuthConsumerScopeUser), r.GETv2(api.getBookmarksHandler), r.POSTv2(api.postBookmarkHandler))
	r.Handle("/bookmark/{type}/{id}", Scope(sdk.AuthConsumerScopeUser), r.DELETEv2(api.deleteBookmarkHandler))

	// Project
	r.Handle("/project", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getProjectsHandler), r.POST(api.postProjectHandler))
	r.Handle("/project/{permProjectKey}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getProjectHandler), r.PUT(api.updateProjectHandler), r.DELETE(api.deleteProjectHandler))
	r.Handle("/project/{permProjectKey}/labels", Scope(sdk.AuthConsumerScopeProject), r.PUT(api.putProjectLabelsHandler))
	r.Handle("/project/{permProjectKey}/group", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postGroupInProjectHandler))
	r.Handle("/project/{permProjectKey}/group/{groupName}", Scope(sdk.AuthConsumerScopeProject), r.PUT(api.putGroupRoleOnProjectHandler), r.DELETE(api.deleteGroupFromProjectHandler))
	r.Handle("/project/{permProjectKey}/variable", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getVariablesInProjectHandler))
	r.Handle("/project/{permProjectKey}/encrypt", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postEncryptVariableHandler), r.DELETE(api.deleteEncryptVariableHandler))
	r.Handle("/project/{permProjectKey}/encrypt/list", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getListEncryptVariableHandler))
	r.Handle("/project/{permProjectKey}/variable/audit", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getVariablesAuditInProjectnHandler))
	r.Handle("/project/{permProjectKey}/variable/{name}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getVariableInProjectHandler), r.POST(api.addVariableInProjectHandler), r.PUT(api.updateVariableInProjectHandler), r.DELETE(api.deleteVariableFromProjectHandler))
	r.Handle("/project/{permProjectKey}/variable/{name}/audit", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getVariableAuditInProjectHandler))
	r.Handle("/project/{permProjectKey}/applications", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getApplicationsHandler), r.POST(api.addApplicationHandler))
	r.Handle("/project/{permProjectKey}/integrations", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getProjectIntegrationsHandler), r.POST(api.postProjectIntegrationHandler))
	r.Handle("/project/{permProjectKeyWithHooksAllowed}/integrations/{integrationName}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getProjectIntegrationHandler), r.PUT(api.putProjectIntegrationHandler), r.DELETE(api.deleteProjectIntegrationHandler))
	r.Handle("/project/{permProjectKey}/integrations/{integrationName}/workerhooks", Scopes(sdk.AuthConsumerScopeProject, sdk.AuthConsumerScopeRunExecution), r.GET(api.getProjectIntegrationWorkerHookHandler), r.POST(api.postProjectIntegrationWorkerHookHandler))
	r.Handle("/project/{permProjectKey}/notifications", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getProjectNotificationsHandler, DEPRECATED))
	r.Handle("/project/{permProjectKey}/keys", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getKeysInProjectHandler), r.POST(api.addKeyInProjectHandler))
	r.Handle("/project/{permProjectKey}/keys/{name}", Scope(sdk.AuthConsumerScopeProject), r.DELETE(api.deleteKeyInProjectHandler))
	r.Handle("/project/{permProjectKey}/keys/{name}/disable", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postDisableKeyInProjectHandler))
	r.Handle("/project/{permProjectKey}/keys/{name}/enable", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postEnableKeyInProjectHandler))

	// Import Application
	r.Handle("/project/{permProjectKey}/import/application", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postApplicationImportHandler))
	// Export Application
	r.Handle("/project/{permProjectKey}/export/application/{applicationName}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getApplicationExportHandler))

	// Application
	r.Handle("/project/{permProjectKey}/application/{applicationName}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getApplicationHandler), r.PUT(api.updateApplicationHandler), r.DELETE(api.deleteApplicationHandler))
	r.Handle("/project/{permProjectKey}/application/{applicationName}/ascode", Scope(sdk.AuthConsumerScopeProject), r.PUT(api.updateAsCodeApplicationHandler))
	r.Handle("/project/{permProjectKey}/application/{applicationName}/metrics/{metricName}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getApplicationMetricHandler))
	r.Handle("/project/{permProjectKey}/application/{applicationName}/keys", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getKeysInApplicationHandler), r.POST(api.addKeyInApplicationHandler))
	r.Handle("/project/{permProjectKey}/application/{applicationName}/keys/{name}", Scope(sdk.AuthConsumerScopeProject), r.DELETE(api.deleteKeyInApplicationHandler))
	r.Handle("/project/{permProjectKey}/application/{applicationName}/vcsinfos", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getApplicationVCSInfosHandler))
	r.Handle("/project/{permProjectKey}/application/{applicationName}/clone", Scope(sdk.AuthConsumerScopeProject), r.POST(api.cloneApplicationHandler))
	r.Handle("/project/{permProjectKey}/application/{applicationName}/variable", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getVariablesInApplicationHandler))
	r.Handle("/project/{permProjectKey}/application/{applicationName}/variable/audit", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getVariablesAuditInApplicationHandler))
	r.Handle("/project/{permProjectKey}/application/{applicationName}/variable/{name}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getVariableInApplicationHandler), r.POST(api.addVariableInApplicationHandler), r.PUT(api.updateVariableInApplicationHandler), r.DELETE(api.deleteVariableFromApplicationHandler))
	r.Handle("/project/{permProjectKey}/application/{applicationName}/variable/{name}/audit", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getVariableAuditInApplicationHandler))
	// Application deployment
	r.Handle("/project/{permProjectKey}/application/{applicationName}/deployment/config/{integration}", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postApplicationDeploymentStrategyConfigHandler), r.GET(api.getApplicationDeploymentStrategyConfigHandler), r.DELETE(api.deleteApplicationDeploymentStrategyConfigHandler))
	r.Handle("/project/{permProjectKey}/application/{applicationName}/deployment/config", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getApplicationDeploymentStrategiesConfigHandler))
	r.Handle("/project/{permProjectKey}/application/{applicationName}/metadata/{metadata}", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postApplicationMetadataHandler))

	// Pipeline
	r.Handle("/project/{permProjectKey}/pipeline", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getPipelinesHandler), r.POST(api.addPipelineHandler))
	r.Handle("/project/{permProjectKey}/pipeline/{pipelineKey}/parameter", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getParametersInPipelineHandler))
	r.Handle("/project/{permProjectKey}/pipeline/{pipelineKey}/parameter/{name}", Scope(sdk.AuthConsumerScopeProject), r.POST(api.addParameterInPipelineHandler), r.PUT(api.updateParameterInPipelineHandler), r.DELETE(api.deleteParameterFromPipelineHandler))
	r.Handle("/project/{permProjectKey}/pipeline/{pipelineKey}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getPipelineHandler), r.PUT(api.updatePipelineHandler), r.DELETE(api.deletePipelineHandler))
	r.Handle("/project/{permProjectKey}/pipeline/{pipelineKey}/ascode", Scope(sdk.AuthConsumerScopeProject), r.PUT(api.updateAsCodePipelineHandler))
	r.Handle("/project/{permProjectKey}/pipeline/{pipelineKey}/rollback/{auditID}", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postPipelineRollbackHandler))
	r.Handle("/project/{permProjectKey}/pipeline/{pipelineKey}/audits", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getPipelineAuditHandler))
	r.Handle("/project/{permProjectKey}/pipeline/{pipelineKey}/stage", Scope(sdk.AuthConsumerScopeProject), r.POST(api.addStageHandler))
	r.Handle("/project/{permProjectKey}/pipeline/{pipelineKey}/stage/condition", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getStageConditionsHandler))
	r.Handle("/project/{permProjectKey}/pipeline/{pipelineKey}/stage/move", Scope(sdk.AuthConsumerScopeProject), r.POST(api.moveStageHandler))
	r.Handle("/project/{permProjectKey}/pipeline/{pipelineKey}/stage/{stageID}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getStageHandler), r.PUT(api.updateStageHandler), r.DELETE(api.deleteStageHandler))
	r.Handle("/project/{permProjectKey}/pipeline/{pipelineKey}/stage/{stageID}/job", Scope(sdk.AuthConsumerScopeProject), r.POST(api.addJobToStageHandler))
	r.Handle("/project/{permProjectKey}/pipeline/{pipelineKey}/stage/{stageID}/job/{jobID}", Scope(sdk.AuthConsumerScopeProject), r.PUT(api.updateJobHandler), r.DELETE(api.deleteJobHandler))

	// Preview pipeline
	r.Handle("/project/{permProjectKey}/preview/pipeline", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postPipelinePreviewHandler))
	// Import pipeline
	r.Handle("/project/{permProjectKey}/import/pipeline", Scope(sdk.AuthConsumerScopeProject), r.POST(api.importPipelineHandler))
	// Import pipeline (ONLY USE FOR UI)
	r.Handle("/project/{permProjectKey}/import/pipeline/{pipelineKey}", Scope(sdk.AuthConsumerScopeProject), r.PUT(api.putImportPipelineHandler))
	// Export pipeline
	r.Handle("/project/{permProjectKey}/export/pipeline/{pipelineKey}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getPipelineExportHandler))

	r.Handle("/project/{key}/type/{type}/access", Scope(sdk.AuthConsumerScopeService), r.GET(api.getProjectAccessHandler))
	r.Handle("/project/{permProjectKey}/workflows", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postWorkflowHandler), r.GET(api.getWorkflowsHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowNameAdvanced}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getWorkflowHandler), r.PUT(api.putWorkflowHandler), r.DELETE(api.deleteWorkflowHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/delete/dependencies", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getWorkflowDependenciesHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/retention/maxruns", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postWorkflowMaxRunHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/retention/dryrun", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postWorkflowRetentionPolicyDryRun))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/retention/suggest", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getRetentionPolicySuggestionHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/integration/{integrationID}", Scope(sdk.AuthConsumerScopeProject), r.DELETE(api.deleteWorkflowEventsIntegrationHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/icon", Scope(sdk.AuthConsumerScopeProject), r.PUT(api.putWorkflowIconHandler), r.DELETE(api.deleteWorkflowIconHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/ascode", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postWorkflowAsCodeHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/ascode/events/resync", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postWorkflowAsCodeEventsResyncHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/label", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postWorkflowLabelHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/label/{labelID}", Scope(sdk.AuthConsumerScopeProject), r.DELETE(api.deleteWorkflowLabelHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/rollback/{auditID}", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postWorkflowRollbackHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/notifications/conditions", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getWorkflowNotificationsConditionsHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/groups", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postWorkflowGroupHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/groups/{groupName}", Scope(sdk.AuthConsumerScopeProject), r.PUT(api.putWorkflowGroupHandler), r.DELETE(api.deleteWorkflowGroupHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/hooks/{uuid}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getWorkflowHookHandler))
	r.Handle("/project/{key}/workflow/{permWorkflowName}/node/{nodeID}/hook/model", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getWorkflowHookModelsHandler))
	r.Handle("/project/{key}/workflow/{permWorkflowName}/node/{nodeID}/outgoinghook/model", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getWorkflowOutgoingHookModelsHandler))

	// Outgoing hook model
	r.Handle("/workflow/outgoinghook/model", ScopeNone(), r.GET(api.getWorkflowOutgoingHookModelsHandler))

	// Preview workflows
	r.Handle("/project/{permProjectKey}/preview/workflows", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postWorkflowPreviewHandler))
	// Import workflows
	r.Handle("/project/{permProjectKey}/import/workflows", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postWorkflowImportHandler))
	// Import workflows (ONLY USE FOR UI EDIT AS CODE)
	r.Handle("/project/{key}/import/workflows/{permWorkflowName}", Scope(sdk.AuthConsumerScopeProject), r.PUT(api.putWorkflowImportHandler))
	// Export workflows
	r.Handle("/project/{key}/export/workflows/{permWorkflowName}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getWorkflowExportHandler))
	// Pull workflows
	r.Handle("/project/{key}/pull/workflows/{permWorkflowName}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getWorkflowPullHandler))
	// Push workflows
	r.Handle("/project/{permProjectKey}/push/workflows", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postWorkflowPushHandler))

	// Workflows run
	r.Handle("/project/{permProjectKey}/runs", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getWorkflowAllRunsHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowNameAdvanced}/runs", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowRunsHandler), r.POSTEXECUTE(api.postWorkflowRunHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/branch/{branch}", Scope(sdk.AuthConsumerScopeRun), r.DELETE(api.deleteWorkflowRunsBranchHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/latest", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getLatestWorkflowRunHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/tags", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowRunTagsHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/num", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowRunNumHandler), r.POST(api.postWorkflowRunNumHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowNameAdvanced}/runs/{number}", Scopes(sdk.AuthConsumerScopeRun, sdk.AuthConsumerScopeRunExecution), r.GET(api.getWorkflowRunHandler), r.DELETE(api.deleteWorkflowRunHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/{number}/stop", Scope(sdk.AuthConsumerScopeRun), r.POSTEXECUTE(api.stopWorkflowRunHandler, MaintenanceAware()))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/{number}/vcs/resync", Scope(sdk.AuthConsumerScopeRun), r.POSTEXECUTE(api.postResyncVCSWorkflowRunHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowNameAdvanced}/runs/{number}/artifacts/links", Scopes(sdk.AuthConsumerScopeRun, sdk.AuthConsumerScopeRunExecution), r.GET(api.getWorkflowRunArtifactLinksHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowNameAdvanced}/runs/{number}/results", Scopes(sdk.AuthConsumerScopeRun, sdk.AuthConsumerScopeRunExecution), r.GET(api.getWorkflowRunResultsHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/{number}/nodes/{nodeRunID}", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowNodeRunHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/{number}/nodes/{nodeRunID}/results", Scopes(sdk.AuthConsumerScopeRun, sdk.AuthConsumerScopeRunExecution), r.GET(api.getWorkflowNodeRunResultsHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/{number}/nodes/{nodeRunID}/stop", Scope(sdk.AuthConsumerScopeRun), r.POSTEXECUTE(api.stopWorkflowNodeRunHandler, MaintenanceAware()))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/{number}/nodes/{nodeID}/history", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowNodeRunHistoryHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/{number}/{nodeName}/commits", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowCommitsHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/{number}/nodes/{nodeRunID}/job/{runJobID}/info", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowNodeRunJobSpawnInfosHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/nodes/{nodeRunID}/job/{runJobID}/service/{serviceName}/link", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowNodeRunJobServiceLinkHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/nodes/{nodeRunID}/job/{runJobID}/links", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowNodeRunJobStepLinksHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/nodes/{nodeRunID}/job/{runJobID}/step/{stepOrder}/link", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowNodeRunJobStepLinkHandler))
	r.Handle("/project/{key}/workflows/{workflowID}/type/{type}/access", Scope(sdk.AuthConsumerScopeService), r.GET(api.getWorkflowAccessHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/node/{nodeID}/triggers/condition", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowTriggerConditionHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/hook/triggers/condition", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowTriggerHookConditionHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/triggers/condition", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowTriggerConditionHandler))
	r.Handle("/project/{key}/workflows/{permWorkflowName}/runs/{number}/nodes/{nodeRunID}/release", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTEXECUTE(api.releaseApplicationWorkflowHandler, MaintenanceAware()))
	r.Handle("/project/{key}/workflows/{permWorkflowNameAdvanced}/runs/{number}/hooks/{hookRunID}/callback", Scope(sdk.AuthConsumerScopeRun), r.POST(api.postWorkflowJobHookCallbackHandler, MaintenanceAware()))
	r.Handle("/project/{key}/workflows/{permWorkflowNameAdvanced}/runs/{number}/hooks/{hookRunID}/details", Scope(sdk.AuthConsumerScopeRun), r.GET(api.getWorkflowJobHookDetailsHandler))

	// Environment
	r.Handle("/project/{permProjectKey}/environment", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getEnvironmentsHandler), r.POST(api.addEnvironmentHandler))
	r.Handle("/project/{permProjectKey}/environment/import", Scope(sdk.AuthConsumerScopeProject), r.POST(api.importNewEnvironmentHandler, DEPRECATED))
	r.Handle("/project/{permProjectKey}/environment/import/{environmentName}", Scope(sdk.AuthConsumerScopeProject), r.POST(api.importIntoEnvironmentHandler, DEPRECATED))
	r.Handle("/project/{permProjectKey}/environment/{environmentName}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getEnvironmentHandler), r.PUT(api.updateEnvironmentHandler), r.DELETE(api.deleteEnvironmentHandler))
	r.Handle("/project/{permProjectKey}/environment/{environmentName}/ascode", Scope(sdk.AuthConsumerScopeProject), r.PUT(api.updateAsCodeEnvironmentHandler))
	r.Handle("/project/{permProjectKey}/environment/{environmentName}/usage", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getEnvironmentUsageHandler))
	r.Handle("/project/{permProjectKey}/environment/{environmentName}/keys", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getKeysInEnvironmentHandler), r.POST(api.addKeyInEnvironmentHandler))
	r.Handle("/project/{permProjectKey}/environment/{environmentName}/keys/{name}", Scope(sdk.AuthConsumerScopeProject), r.DELETE(api.deleteKeyInEnvironmentHandler))
	r.Handle("/project/{permProjectKey}/environment/{environmentName}/clone/{cloneName}", Scope(sdk.AuthConsumerScopeProject), r.POST(api.cloneEnvironmentHandler))
	r.Handle("/project/{permProjectKey}/environment/{environmentName}/variable", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getVariablesInEnvironmentHandler))
	r.Handle("/project/{permProjectKey}/environment/{environmentName}/variable/{name}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getVariableInEnvironmentHandler), r.POST(api.addVariableInEnvironmentHandler), r.PUT(api.updateVariableInEnvironmentHandler), r.DELETE(api.deleteVariableFromEnvironmentHandler))
	r.Handle("/project/{permProjectKey}/environment/{environmentName}/variable/{name}/audit", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getVariableAuditInEnvironmentHandler))

	// Import Environment
	r.Handle("/project/{permProjectKey}/import/environment", Scope(sdk.AuthConsumerScopeProject), r.POST(api.postEnvironmentImportHandler))
	// Export Environment
	r.Handle("/project/{permProjectKey}/export/environment/{environmentName}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getEnvironmentExportHandler))

	// Workflow queue
	r.Handle("/queue/workflows", Scope(sdk.AuthConsumerScopeRunExecution), r.GET(api.getWorkflowJobQueueHandler, MaintenanceAware()))
	r.Handle("/queue/workflows/count", Scope(sdk.AuthConsumerScopeRunExecution), r.GET(api.countWorkflowJobQueueHandler, MaintenanceAware()))
	r.Handle("/queue/workflows/{permJobID}/take", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTEXECUTE(api.postTakeWorkflowJobHandler, MaintenanceAware()))
	r.Handle("/queue/workflows/{permJobID}/cache/{tag}/links", Scope(sdk.AuthConsumerScopeRunExecution), r.GET(api.getWorkerCacheLinkHandler, MaintenanceAware()))
	r.Handle("/queue/workflows/{permJobID}/book", Scope(sdk.AuthConsumerScopeRunExecution), r.POST(api.postBookWorkflowJobHandler, MaintenanceAware()), r.DELETE(api.deleteBookWorkflowJobHandler, MaintenanceAware()))
	r.Handle("/queue/workflows/{permJobID}/infos", Scope(sdk.AuthConsumerScopeRunExecution), r.GET(api.getWorkflowJobHandler, MaintenanceAware()))
	r.Handle("/queue/workflows/{permJobID}/spawn/infos", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTEXECUTE(api.postSpawnInfosWorkflowJobHandler, MaintenanceAware()))
	r.Handle("/queue/workflows/{permJobID}/result", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTEXECUTE(api.postWorkflowJobResultHandler, MaintenanceAware()))
	r.Handle("/queue/workflows/{permJobID}/run/results", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTEXECUTE(api.postWorkflowRunResultsHandler))
	r.Handle("/queue/workflows/{permJobID}/run/results/check", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTEXECUTE(api.workflowRunResultCheckUploadHandler))
	r.Handle("/queue/workflows/{permJobID}/run/results/promote", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTEXECUTE(api.workflowRunResultPromoteHandler))
	r.Handle("/queue/workflows/{permJobID}/run/results/release", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTEXECUTE(api.workflowRunResultReleaseHandler))
	r.Handle("/queue/workflows/{permJobID}/test", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTEXECUTE(api.postWorkflowJobTestsResultsHandler, MaintenanceAware()))
	r.Handle("/queue/workflows/{permJobID}/tag", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTEXECUTE(api.postWorkflowJobTagsHandler, MaintenanceAware()))
	r.Handle("/queue/workflows/{permJobID}/step", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTEXECUTE(api.postWorkflowJobStepStatusHandler, MaintenanceAware()))
	r.Handle("/queue/workflows/{permJobID}/version", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTEXECUTE(api.postWorkflowJobSetVersionHandler, MaintenanceAware()))

	r.Handle("/variable/type", ScopeNone(), r.GET(api.getVariableTypeHandler))
	r.Handle("/parameter/type", ScopeNone(), r.GET(api.getParameterTypeHandler))
	r.Handle("/notification/type", ScopeNone(), r.GET(api.getUserNotificationTypeHandler))
	r.Handle("/notification/state", ScopeNone(), r.GET(api.getUserNotificationStateValueHandler))

	// Used by CDN to identify if a workflow exists or not, to be able to delete orphan artifacts
	r.Handle("/workflow/run/{id}/exists", Scope(sdk.AuthConsumerScopeService), r.GET(api.getWorkflowRunExistsHandler))

	// RepositoriesManager for projects
	r.Handle("/project/{permProjectKey}/repositories_manager", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getRepositoriesManagerForProjectHandler))
	r.Handle("/project/{permProjectKey}/repositories_manager/{name}/repo", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getRepoFromRepositoriesManagerHandler))
	r.Handle("/project/{permProjectKey}/repositories_manager/{name}/repos", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getReposFromRepositoriesManagerHandler))

	// RepositoriesManager for applications
	r.Handle("/project/{permProjectKey}/repositories_manager/{name}/application/{applicationName}/attach", Scope(sdk.AuthConsumerScopeProject), r.POST(api.attachRepositoriesManagerHandler))
	r.Handle("/project/{permProjectKey}/repositories_manager/{name}/application/{applicationName}/detach", Scope(sdk.AuthConsumerScopeProject), r.POST(api.detachRepositoriesManagerHandler))

	// Suggest
	r.Handle("/suggest/variable/{permProjectKey}", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getVariablesHandler))

	// Requirements
	r.Handle("/requirement/types", ScopeNone(), r.GET(api.getRequirementTypesHandler))
	r.Handle("/requirement/types/{type}", ScopeNone(), r.GET(api.getRequirementTypeValuesHandler))

	// Config
	r.Handle("/config/user", ScopeNone(), r.GET(api.configUserHandler, service.OverrideAuth(service.NoAuthMiddleware)))
	r.Handle("/config/cdn", ScopeNone(), r.GET(api.configCDNHandler))
	r.Handle("/config/api", ScopeNone(), r.GET(api.configAPIHandler))

	r.Handle("/link/driver", ScopeNone(), r.GET(api.getLinkDriversHandler))
	r.Handle("/link/{consumerType}/ask", Scope(sdk.AuthConsumerScopeUser), r.POST(api.postAskLinkExternalUserWithCDSHandler))
	r.Handle("/link/{consumerType}", Scope(sdk.AuthConsumerScopeUser), r.POST(api.postLinkExternalUserWithCDSHandler))

	// Users
	r.Handle("/user", Scope(sdk.AuthConsumerScopeUser), r.GET(api.getUsersHandler))
	r.Handle("/user/schema", Scope(sdk.AuthConsumerScopeUser), r.GET(api.getUserJSONSchema))
	r.Handle("/user/timeline", Scope(sdk.AuthConsumerScopeUser), r.GET(api.getTimelineHandler))
	r.Handle("/user/timeline/filter", Scope(sdk.AuthConsumerScopeUser), r.GET(api.getTimelineFilterHandler), r.POST(api.postTimelineFilterHandler))
	r.Handle("/user/{permUsernamePublic}", Scope(sdk.AuthConsumerScopeUser), r.GET(api.getUserHandler), r.PUT(api.putUserHandler), r.DELETE(api.deleteUserHandler))
	r.Handle("/user/{permUsernamePublic}/group", Scope(sdk.AuthConsumerScopeUser), r.GET(api.getUserGroupsHandler))
	r.Handle("/user/{permUsername}/contact", Scope(sdk.AuthConsumerScopeUser), r.GET(api.getUserContactsHandler))
	r.Handle("/user/{permUsername}/link", Scope(sdk.AuthConsumerScopeUser), r.GET(api.getUserLinksHandler))
	r.Handle("/user/{permUsername}/auth/consumer", Scope(sdk.AuthConsumerScopeAccessToken), r.GET(api.getConsumersByUserHandler), r.POST(api.postConsumerByUserHandler))
	r.Handle("/user/{permUsername}/auth/consumer/{permConsumerID}", Scope(sdk.AuthConsumerScopeAccessToken), r.DELETE(api.deleteConsumerByUserHandler))
	r.Handle("/user/{permUsername}/auth/consumer/{permConsumerID}/regen", Scope(sdk.AuthConsumerScopeAccessToken), r.POST(api.postConsumerRegenByUserHandler))
	r.Handle("/user/{permUsername}/auth/session", Scope(sdk.AuthConsumerScopeAccessToken), r.GET(api.getSessionsByUserHandler))
	r.Handle("/user/{permUsername}/auth/session/{permSessionID}", Scope(sdk.AuthConsumerScopeAccessToken), r.DELETE(api.deleteSessionByUserHandler))

	// Workers
	r.Handle("/worker", Scope(sdk.AuthConsumerScopeHatchery), r.GET(api.getWorkersHandler))
	r.Handle("/worker/refresh", ScopeNone(), r.POST(api.postRefreshWorkerHandler, MaintenanceAware()))
	r.Handle("/worker/waiting", ScopeNone(), r.POST(api.workerWaitingHandler, MaintenanceAware()))

	// Worker models
	r.Handle("/worker/model", Scopes(sdk.AuthConsumerScopeWorkerModel, sdk.AuthConsumerScopeRunExecution), r.POST(api.postWorkerModelHandler), r.GET(api.getWorkerModelsHandler))
	r.Handle("/worker/model/enabled", Scope(sdk.AuthConsumerScopeWorkerModel), r.GET(api.getWorkerModelsEnabledHandler))
	r.Handle("/worker/model/type", Scope(sdk.AuthConsumerScopeWorkerModel), r.GET(api.getWorkerModelTypesHandler))
	r.Handle("/worker/model/capability/type", Scope(sdk.AuthConsumerScopeWorkerModel), r.GET(api.getRequirementTypesHandler))
	r.Handle("/worker/model/pattern", Scope(sdk.AuthConsumerScopeWorkerModel), r.POST(api.postAddWorkerModelPatternHandler, service.OverrideAuth(api.authAdminMiddleware)), r.GET(api.getWorkerModelPatternsHandler))
	r.Handle("/worker/model/pattern/{type}/{name}", Scope(sdk.AuthConsumerScopeWorkerModel), r.GET(api.getWorkerModelPatternHandler), r.PUT(api.putWorkerModelPatternHandler, service.OverrideAuth(api.authAdminMiddleware)), r.DELETE(api.deleteWorkerModelPatternHandler, service.OverrideAuth(api.authAdminMiddleware)))
	r.Handle("/worker/model/import", Scope(sdk.AuthConsumerScopeWorkerModel), r.POST(api.postWorkerModelImportHandler))
	r.Handle("/worker/model/{permGroupName}/{permModelName}", Scope(sdk.AuthConsumerScopeWorkerModel), r.GET(api.getWorkerModelHandler), r.PUT(api.putWorkerModelHandler), r.DELETE(api.deleteWorkerModelHandler))
	r.Handle("/worker/model/{permGroupName}/{permModelName}/secret", Scope(sdk.AuthConsumerScopeWorkerModel), r.GET(api.getWorkerModelSecretHandler))
	r.Handle("/worker/model/{permGroupName}/{permModelName}/export", Scope(sdk.AuthConsumerScopeWorkerModel), r.GET(api.getWorkerModelExportHandler))
	r.Handle("/worker/model/{permGroupName}/{permModelName}/usage", Scope(sdk.AuthConsumerScopeWorkerModel), r.GET(api.getWorkerModelUsageHandler))
	r.Handle("/worker/model/{permGroupName}/{permModelName}/book", Scope(sdk.AuthConsumerScopeWorkerModel), r.PUT(api.putBookWorkerModelHandler, MaintenanceAware()))
	r.Handle("/worker/model/{permGroupName}/{permModelName}/error", Scope(sdk.AuthConsumerScopeWorkerModel), r.PUT(api.putSpawnErrorWorkerModelHandler, MaintenanceAware()))

	r.Handle("/worker/{id}/disable", Scope(sdk.AuthConsumerScopeHatchery), r.POST(api.disableWorkerHandler, MaintenanceAware()))
	r.Handle("/worker/{name}", Scope(sdk.AuthConsumerScopeService), r.GET(api.getWorkerHandler))

	r.Handle("/project/{permProjectKey}/worker/model", Scope(sdk.AuthConsumerScopeWorkerModel), r.GET(api.getWorkerModelsForProjectHandler))
	r.Handle("/group/{permGroupName}/worker/model", Scope(sdk.AuthConsumerScopeWorkerModel), r.GET(api.getWorkerModelsForGroupHandler))

	// Workflows
	r.Handle("/workflow/search", Scope(sdk.AuthConsumerScopeProject), r.GET(api.getSearchWorkflowHandler))
	r.Handle("/workflow/hook", Scope(sdk.AuthConsumerScopeHooks), r.GET(api.getWorkflowHooksHandler))
	r.Handle("/workflow/hook/executions", Scope(sdk.AuthConsumerScopeHooks), r.GET(api.getWorkflowHookExecutionsHandler))
	r.Handle("/workflow/hook/model/{model}", ScopeNone(), r.GET(api.getWorkflowHookModelHandler), r.POST(api.postWorkflowHookModelHandler, service.OverrideAuth(api.authAdminMiddleware)), r.PUT(api.putWorkflowHookModelHandler, service.OverrideAuth(api.authAdminMiddleware)))

	// SSE
	r.Handle("/ws", ScopeNone(), r.GET(api.getWebsocketHandler))

	// Engine µServices
	r.Handle("/services/heartbeat", Scope(sdk.AuthConsumerScopeService), r.POST(api.postServiceHearbeatHandler))
	r.Handle("/services/{type}", Scope(sdk.AuthConsumerScopeService), r.GET(api.getServiceHandler))

	// Search
	r.Handle("/search", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getSearchHandler))
	r.Handle("/search/filter", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getSearchFiltersHandler))

	// Templates
	r.Handle("/template", Scope(sdk.AuthConsumerScopeTemplate), r.GET(api.getTemplatesHandler), r.POST(api.postTemplateHandler))
	r.Handle("/template/push", Scope(sdk.AuthConsumerScopeTemplate), r.POST(api.postTemplatePushHandler))
	r.Handle("/template/{permGroupName}/{permTemplateSlug}", Scope(sdk.AuthConsumerScopeTemplate), r.GET(api.getTemplateHandler), r.PUT(api.putTemplateHandler), r.DELETE(api.deleteTemplateHandler))
	r.Handle("/template/{permGroupName}/{permTemplateSlug}/pull", Scope(sdk.AuthConsumerScopeTemplate), r.POST(api.postTemplatePullHandler))
	r.Handle("/template/{permGroupName}/{permTemplateSlug}/audit", Scope(sdk.AuthConsumerScopeTemplate), r.GET(api.getTemplateAuditsHandler))
	r.Handle("/template/{groupName}/{templateSlug}/apply", Scope(sdk.AuthConsumerScopeTemplate), r.POST(api.postTemplateApplyHandler))
	r.Handle("/template/{groupName}/{templateSlug}/bulk", Scope(sdk.AuthConsumerScopeTemplate), r.POST(api.postTemplateBulkHandler))
	r.Handle("/template/{groupName}/{templateSlug}/bulk/{bulkID}", Scope(sdk.AuthConsumerScopeTemplate), r.GET(api.getTemplateBulkHandler))
	r.Handle("/template/{groupName}/{templateSlug}/instance", Scope(sdk.AuthConsumerScopeTemplate), r.GET(api.getTemplateInstancesHandler))
	r.Handle("/template/{groupName}/{templateSlug}/instance/{instanceID}", Scope(sdk.AuthConsumerScopeTemplate), r.DELETE(api.deleteTemplateInstanceHandler))
	r.Handle("/template/{groupName}/{templateSlug}/usage", Scope(sdk.AuthConsumerScopeTemplate), r.GET(api.getTemplateUsageHandler))

	r.Handle("/v2/auth/consumer/hatchery/signin", ScopeNone(), r.POSTv2(api.postAuthHatcherySigninHandler, service.OverrideAuth(service.NoAuthMiddleware), MaintenanceAware()))

	r.Handle("/v2/config/vcs/gpgkeys", ScopeNone(), r.GETv2(api.configVCSGPGKeysHandler))
	r.Handle("/v2/config/cdn", ScopeNone(), r.GETv2(api.configV2CDNHandler))

	r.Handle("/v2/entity/{entityType}", ScopeNone(), r.GETv2(api.getEntitiesHandler))
	r.Handle("/v2/entity/{entityType}/check", ScopeNone(), r.POSTv2(api.postEntityCheckHandler))

	r.Handle("/v2/group/{name}/permission", Scope(sdk.AuthConsumerScopeGroup), r.GETv2(api.getGroupPermissionHandler))

	r.Handle("/v2/hatchery", Scopes(sdk.AuthConsumerScopeHatchery, sdk.AuthConsumerScopeService), r.GETv2(api.getHatcheriesHandler), r.POSTv2(api.postHatcheryHandler))
	r.Handle("/v2/hatchery/ws", Scope(sdk.AuthConsumerScopeHatchery), r.GETv2(api.getHatcheryWebsocketHandler))
	r.Handle("/v2/hatchery/heartbeat", Scope(sdk.AuthConsumerScopeHatchery), r.POSTv2(api.postHatcheryHeartbeatHandler))
	r.Handle("/v2/hatchery/capacity", Scope(sdk.AuthConsumerScopeHatchery), r.GETv2(api.getHatcheriesCapacityHandler), r.POSTv2(api.postHatcheryCapacityHandler))
	r.Handle("/v2/hatchery/{hatcheryIdentifier}", Scope(sdk.AuthConsumerScopeHatchery), r.GETv2(api.getHatcheryHandler), r.DELETEv2(api.deleteHatcheryHandler))
	r.Handle("/v2/hatchery/{hatcheryIdentifier}/regen", Scope(sdk.AuthConsumerScopeHatchery), r.POSTv2(api.postHatcheryRegenTokenHandler))

	r.Handle("/v2/hooks/workflows", Scope(sdk.AuthConsumerScopeHooks), r.POSTv2(api.postRetrieveWorkflowToTriggerHandler))
	r.Handle("/v2/hooks/workflows/hook/{hookID}", Scope(sdk.AuthConsumerScopeHooks), r.GETv2(api.getV2WorkflowHookHandler))
	r.Handle("/v2/hooks/workflows/hooks/schedulers", Scope(sdk.AuthConsumerScopeHooks), r.GETv2(api.getV2AllSchedulerHooksHandler))
	r.Handle("/v2/hooks/event/signKey", Scope(sdk.AuthConsumerScopeHooks), r.POSTv2(api.postHookEventRetrieveSignKeyHandler))
	r.Handle("/v2/hooks/event/signKey/{uuid}", Scope(sdk.AuthConsumerScopeHooks), r.GETv2(api.getRetrieveSignKeyOperationHandler))
	r.Handle("/v2/hooks/event/user", Scope(sdk.AuthConsumerScopeHooks), r.POSTv2(api.postRetrieveEventUserHandler))
	r.Handle("/v2/hooks/repositories/{vcsServer}/{repositoryName}", Scope(sdk.AuthConsumerScopeHooks), r.GETv2(api.getHooksRepositoriesHandler))
	r.Handle("/v2/hooks/{projectKey}/vcs/{vcsServer}/repository/{repositoryName}/insight/{commit}/{insightKey}", Scope(sdk.AuthConsumerScopeHooks), r.POSTv2(api.postInsightReportHandler))
	r.Handle("/v2/hooks/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/workflow/{workflow}/run", Scope(sdk.AuthConsumerScopeHooks), r.POSTv2(api.postWorkflowRunFromHookV2Handler))

	r.Handle("/v2/jsonschema/{type}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getJsonSchemaHandler))

	r.Handle("/v2/organization", Scope(sdk.AuthConsumerScopeAdmin), r.POSTv2(api.postOrganizationHandler), r.GETv2(api.getOrganizationsHandler))
	r.Handle("/v2/organization/{organizationIdentifier}", Scope(sdk.AuthConsumerScopeAdmin), r.GETv2(api.getOrganizationHandler), r.DELETEv2(api.deleteOrganizationHandler))

	r.Handle("/v2/rbac", Scope(sdk.AuthConsumerScopeAdmin), r.GETv2(api.getPermissionsHandler))
	r.Handle("/v2/rbac/import", Scope(sdk.AuthConsumerScopeAdmin), r.POSTv2(api.postImportRBACHandler))
	r.Handle("/v2/rbac/{rbacIdentifier}", Scope(sdk.AuthConsumerScopeAdmin), r.GETv2(api.getRBACHandler), r.DELETEv2(api.deleteRBACHandler))
	r.Handle("/v2/rbac/access/project/session/check", ScopeNone(), r.POSTv2(api.getCheckSessionProjectAccessHandler))

	r.Handle("/v2/region", Scope(sdk.AuthConsumerScopeAdmin), r.POSTv2(api.postRegionHandler), r.GETv2(api.getRegionsHandler))
	r.Handle("/v2/region/{regionIdentifier}", Scope(sdk.AuthConsumerScopeAdmin), r.GETv2(api.getRegionHandler), r.DELETEv2(api.deleteRegionHandler))

	r.Handle("/v2/migrate/project/{projectKey}/variableset/item", Scope(sdk.AuthConsumerScopeProject), r.POSTv2(api.postMigrateProjectVariableHandler))
	r.Handle("/v2/migrate/project/{projectKey}/variableset/application", Scope(sdk.AuthConsumerScopeProject), r.POSTv2(api.postMigrateApplicationVariableToVariableSetHandler))
	r.Handle("/v2/migrate/project/{projectKey}/variableset/application/integration", Scope(sdk.AuthConsumerScopeProject), r.POSTv2(api.postMigrateApplicationIntegrationVariableToVariableSetHandler))
	r.Handle("/v2/migrate/project/{projectKey}/variableset/environment", Scope(sdk.AuthConsumerScopeProject), r.POSTv2(api.postMigrateEnvironmentVariableToVariableSetHandler))
	r.Handle("/v2/migrate/project/{projectKey}/variableset/ascode", Scope(sdk.AuthConsumerScopeProject), r.POSTv2(api.postMigrateAsCodeVariableToVariableSetItemHandler))
	r.Handle("/v2/project", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectsV2Handler))
	r.Handle("/v2/project/{projectKey}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectV2Handler), r.PUTv2(api.updateProjectV2Handler), r.DELETEv2(api.deleteProjectV2Handler))

	r.Handle("/v2/project/{projectKey}/concurrency", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectConcurrenciesHandler), r.POSTv2(api.postProjectConcurrencyHandler))
	r.Handle("/v2/project/{projectKey}/concurrency/{concurrencyName}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectConcurrencyHandler), r.PUTv2(api.putProjectConcurrencyHandler), r.DELETEv2(api.deleteProjectConcurrencyHandler))
	r.Handle("/v2/project/{projectKey}/concurrency/{concurrencyName}/runs", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectConcurrencyRunsHandler))
	r.Handle("/v2/project/{projectKey}/distantrepository", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectDistantRepositoryAllHandler))

	r.Handle("/v2/project/{projectKey}/resources", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectJobResourcesHandler))
	r.Handle("/v2/project/{projectKey}/hook", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectHooksHandler), r.POSTv2(api.postProjectHookHandler))
	r.Handle("/v2/project/{projectKey}/hook/{uuid}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectHookHandler), r.DELETEv2(api.deleteProjectHookHandler))

	r.Handle("/v2/project/{projectKey}/integrations", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectV2IntegrationsHandler), r.POSTv2(api.postProjectV2IntegrationHandler))
	r.Handle("/v2/project/{projectKey}/integrations/{integrationName}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectV2IntegrationHandler), r.PUTv2(api.putProjectV2IntegrationHandler), r.DELETEv2(api.deleteProjectV2IntegrationHandler))
	r.Handle("/v2/project/{projectKey}/integrations/{integrationName}/workerhooks", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getV2ProjectIntegrationWorkerHookHandler), r.POSTv2(api.postV2ProjectIntegrationWorkerHookHandler))
	r.Handle("/v2/project/{projectKey}/keys", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getKeysInProjectV2Handler), r.POSTv2(api.addKeyInProjectV2Handler))
	r.Handle("/v2/project/{projectKey}/keys/{name}", Scope(sdk.AuthConsumerScopeProject), r.DELETEv2(api.deleteKeyInProjectV2Handler))
	r.Handle("/v2/project/{projectKey}/keys/{name}/disable", Scope(sdk.AuthConsumerScopeProject), r.POSTv2(api.postDisableKeyInProjectV2Handler))
	r.Handle("/v2/project/{projectKey}/keys/{name}/enable", Scope(sdk.AuthConsumerScopeProject), r.POSTv2(api.postEnableKeyInProjectV2Handler))

	r.Handle("/v2/project/{projectKey}/type/{type}/access", Scope(sdk.AuthConsumerScopeService), r.GETv2(api.getProjectV2AccessHandler))

	r.Handle("/v2/project/{projectKey}/notification", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectNotifsHandler), r.POSTv2(api.postProjectNotificationHandler))
	r.Handle("/v2/project/{projectKey}/notification/{notification}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectNotificationHandler), r.PUTv2(api.putProjectNotificationHandler), r.DELETEv2(api.deleteProjectNotificationHandler))

	r.Handle("/v2/project/{projectKey}/repositories_manager/{name}/repos", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getReposFromRepositoriesManagerV2Handler))

	r.Handle("/v2/project/{projectKey}/variableset", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectVariableSetsHandler), r.POSTv2(api.postProjectVariableSetHandler))
	r.Handle("/v2/project/{projectKey}/variableset/{variableSetName}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectVariableSetHandler), r.DELETEv2(api.deleteProjectVariableSetHandler))
	r.Handle("/v2/project/{projectKey}/variableset/{variableSetName}/item", Scope(sdk.AuthConsumerScopeProject), r.POSTv2(api.postProjectVariableSetItemHandler))
	r.Handle("/v2/project/{projectKey}/variableset/{variableSetName}/item/{itemName}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectVariableSetItemHandler), r.PUTv2(api.putProjectVariableSetItemHandler), r.DELETEv2(api.deleteProjectVariableSetItemHandler))
	r.Handle("/v2/project/{projectKey}/vcs", Scope(sdk.AuthConsumerScopeProject), r.POSTv2(api.postVCSProjectHandler), r.GETv2(api.getVCSProjectAllHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}", Scope(sdk.AuthConsumerScopeProject), r.PUTv2(api.putVCSProjectHandler), r.DELETEv2(api.deleteVCSProjectHandler), r.GETv2(api.getVCSProjectHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository", Scope(sdk.AuthConsumerScopeProject), r.POSTv2(api.postProjectRepositoryHandler), r.GETv2(api.getVCSProjectRepositoryAllHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectRepositoryHandler), r.DELETEv2(api.deleteProjectRepositoryHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/action/{actionName}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getActionV2Handler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/analysis", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectRepositoryAnalysesHandler), r.POSTv2(api.postRepositoryAnalysisHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/analysis/{analysisID}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectRepositoryAnalysisHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/branches", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectRepositoryBranchesHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/tags", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectRepositoryTagsHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/forks", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectRepositoryForksHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/entities", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectEntitiesHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/entities/{entityType}/{entityName}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectEntityHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/events", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectRepositoryEventsHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/events/{eventID}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectRepositoryEventHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/workermodel", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getWorkerModelsV2Handler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/workermodel/{workerModelName}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getWorkerModelV2Handler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/workflow/{workflow}/run", Scope(sdk.AuthConsumerScopeProject), r.POSTv2(api.postWorkflowRunV2Handler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/workflow/{workflow}/run-number", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getWorkflowRunNumberHandler), r.PUTv2(api.putWorkflowRunNumberHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/workflow/{workflow}/version", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getWorkflowVersionsHandler))
	r.Handle("/v2/project/{projectKey}/vcs/{vcsIdentifier}/repository/{repositoryIdentifier}/workflow/{workflow}/version/{version}", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getWorkflowVersionHandler), r.DELETEv2(api.deleteWorkflowVersionHandler))
	r.Handle("/v2/project/{projectKey}/run", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunsSearchV2Handler))
	r.Handle("/v2/project/{projectKey}/run/filter", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunsFiltersV2Handler))
	r.Handle("/v2/project/{projectKey}/run/retention", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunRetentionHandler), r.PUTv2(api.putWorkflowRunRetentionHandler))
	r.Handle("/v2/project/{projectKey}/run/retention/dryrun", Scope(sdk.AuthConsumerScopeRun), r.POSTv2(api.postWorkflowRunRetentionDryRunHandler))
	r.Handle("/v2/project/{projectKey}/run/retention/start", Scope(sdk.AuthConsumerScopeRun), r.POSTv2(api.postWorkflowRunRetentionStartHandler))
	// Project run filters (shared filters)
	r.Handle("/v2/project/{projectKey}/run-filter", Scope(sdk.AuthConsumerScopeProject), r.GETv2(api.getProjectRunFiltersHandler), r.POSTv2(api.postProjectRunFilterHandler))
	r.Handle("/v2/project/{projectKey}/run-filter/{filterName}", Scope(sdk.AuthConsumerScopeProject), r.PUTv2(api.putProjectRunFilterHandler), r.DELETEv2(api.deleteProjectRunFilterHandler))
	r.Handle("/v2/project/{projectKey}/run/retention/schema", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunRetentionSchemaHandler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunV2Handler), r.DELETEv2(api.deleteWorkflowRunV2Handler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/restart", Scope(sdk.AuthConsumerScopeRun), r.POSTv2(api.postRestartWorkflowRunHandler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/infos", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunInfoV2Handler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/stop", Scope(sdk.AuthConsumerScopeRun), r.POSTv2(api.postStopWorkflowRunHandler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/job", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunJobsV2Handler), r.POSTv2(api.postStartJobWorkflowRunHandler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/result", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunResultsV2Handler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/job/{jobRunID}", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunJobHandler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/job/{jobRunID}/retry", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunJobRetryHandler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/job/{jobRunID}/infos", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunJobInfosHandler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/job/{jobRunID}/resources", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunJobResourcesHandler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/job/{jobIdentifier}/run", Scope(sdk.AuthConsumerScopeRun), r.POSTv2(api.postRunJobHandler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/job/{jobIdentifier}/stop", Scope(sdk.AuthConsumerScopeRun), r.POSTv2(api.postStopJobHandler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/job/{jobRunID}/logs/links", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunJobLogsLinksV2Handler))
	r.Handle("/v2/project/{projectKey}/run/{workflowRunID}/job/{jobRunID}/service/{serviceName}/link", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunJobServiceLogsLinkV2Handler))
	r.Handle("/v2/run", Scope(sdk.AuthConsumerScopeRun), r.GETv2(api.getWorkflowRunsSearchAllProjectV2Handler))

	r.Handle("/v2/template/workflow/generate", Scope(sdk.AuthConsumerScopeProject), r.POSTv2(api.postGenerateWorkflowFromTemplateHandler))

	r.Handle("/v2/plugin", ScopeNone(), r.POSTv2(api.postImportPluginHandler))
	r.Handle("/v2/plugin/{name}", ScopeNone(), r.GETv2(api.getPluginHandler))

	// Registered before the regionalized queue routes: "filter", "stats" and "overview" are not region names.
	r.Handle("/v2/queue/filter", Scope(sdk.AuthConsumerScopeRunExecution), r.GETv2(api.getQueueFiltersHandler))
	r.Handle("/v2/queue/stats", Scope(sdk.AuthConsumerScopeRunExecution), r.GETv2(api.getQueueStatsHandler))
	r.Handle("/v2/queue/overview", Scope(sdk.AuthConsumerScopeRunExecution), r.GETv2(api.getQueueOverviewHandler))

	r.Handle("/v2/queue/{regionName}/job/{runJobID}", Scope(sdk.AuthConsumerScopeRunExecution), r.GETv2(api.getJobRunQueueInfoHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/info", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTv2(api.postJobRunInfoHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/key/{keyName}", Scope(sdk.AuthConsumerScopeRunExecution), r.GETv2(api.getJobRunProjectV2KeyHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/runinfo", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTv2(api.postRunInfoHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/step", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTv2(api.postJobRunStepHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/worker/take", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTv2(api.postV2WorkerTakeJobHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/worker/refresh", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTv2(api.postV2RefreshWorkerHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/worker/resources", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTv2(api.postWorkerJobResourcesHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/worker/signin", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTv2(api.postV2RegisterWorkerHandler, service.OverrideAuth(service.NoAuthMiddleware), MaintenanceAware()))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/worker/signout", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTv2(api.postV2UnregisterWorkerHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/hatchery/take", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTv2(api.postHatcheryTakeJobRunHandler), r.DELETEv2(api.deleteHatcheryReleaseJobRunHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/hatchery/resources", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTv2(api.postHatcheryJobResourcesHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/result", Scope(sdk.AuthConsumerScopeRunExecution), r.POSTv2(api.postJobResultHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/runresult", Scope(sdk.AuthConsumerScopeRunExecution), r.GETv2(api.getJobRunResultsHandler), r.POSTv2(api.postJobRunResultHandler), r.PUTv2(api.putJobRunResultHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/runresult/synchronize", Scope(sdk.AuthConsumerScopeRunExecution), r.PUTv2(api.putJobRunResultSynchronizeHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/runresult/{runResultID}", Scope(sdk.AuthConsumerScopeRunExecution), r.GETv2(api.getJobRunResultHandler))
	r.Handle("/v2/queue/{regionName}/job/{runJobID}/cache/{cacheKey}/link", Scope(sdk.AuthConsumerScopeRunExecution), r.GETv2(api.getCacheLinkHandler))

	r.Handle("/v2/queue/{regionName}", Scope(sdk.AuthConsumerScopeRunExecution), r.GETv2(api.getJobsQueuedRegionalizedHandler))
	r.Handle("/v2/queue", Scope(sdk.AuthConsumerScopeRunExecution), r.GETv2(api.getJobsQueuedHandler))
	r.Handle("/v2/capacity", Scope(sdk.AuthConsumerScopeRunExecution), r.GETv2(api.getCapacityHandler))
	r.Handle("/v2/resources", Scope(sdk.AuthConsumerScopeAdmin), r.GETv2(api.getJobResourcesRankingHandler))
	r.Handle("/v2/resources/recompute", Scope(sdk.AuthConsumerScopeAdmin), r.POSTv2(api.postRecomputeJobResourcesHandler))

	r.Handle("/v2/worker", Scope(sdk.AuthConsumerScopeHatchery), r.GETv2(api.getWorkersV2Handler))
	r.Handle("/v2/worker/{workerName}", ScopeNone(), r.GETv2(api.getWorkerV2Handler))

	r.Handle("/v2/user/{user}/gpgkey", Scope(sdk.AuthConsumerScopeUser), r.GETv2(api.getUserGPGKeysHandler), r.POSTv2(api.postUserGPGGKeyHandler))
	r.Handle("/v2/user/{user}/permissions", Scope(sdk.AuthConsumerScopeUser), r.GETv2(api.getUserPermissionHandler))
	r.Handle("/v2/user/{user}/gpgkey/{gpgKeyID}", Scope(sdk.AuthConsumerScopeUser), r.DELETEv2(api.deleteUserGPGKey))

	r.Handle("/v2/user/gpgkey/{gpgKeyID}", ScopeNone(), r.GETv2(api.getUserGPGKeyHandler))
	r.Handle("/v2/vcs/gpgkeys/{gpgKeyID}", ScopeNone(), r.GETv2(api.GetVCSPGKeyHandler))

	r.Handle("/v2/ws", ScopeNone(), r.GET(api.getWebsocketV2Handler))

	// Not Found handler
	r.Mux.NotFoundHandler = http.HandlerFunc(r.NotFoundHandler)

	r.computeScopeDetails()
}
