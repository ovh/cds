package cdn

import (
	"context"
	"net/http"

	jwt "github.com/golang-jwt/jwt/v4"
	"github.com/gorilla/mux"
	"github.com/ovh/cds/engine/authentication"
	"github.com/ovh/cds/engine/cache"
	"github.com/ovh/cds/engine/cdn/item"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient"
	cdslog "github.com/ovh/cds/sdk/log"
	"github.com/ovh/cds/sdk/telemetry"
	"github.com/rockbears/log"
)

var (
	keyPermission = cache.Key("cdn", "permission")
)

func (s *Service) jwtMiddleware(ctx context.Context, w http.ResponseWriter, req *http.Request, rc *service.HandlerConfig) (context.Context, error) {
	ctx, end := telemetry.Span(ctx, "router.jwtMiddleware")
	defer end()

	v := authentication.NewVerifier(s.ParsedAPIPublicKey)
	return service.JWTMiddleware(ctx, w, req, rc, v.VerifyJWT)
}

func (s *Service) validJWTMiddleware(ctx context.Context, w http.ResponseWriter, req *http.Request, rc *service.HandlerConfig) (context.Context, error) {
	// Check for valid session based on jwt from context
	if _, ok := ctx.Value(service.ContextJWT).(*jwt.Token); !ok {
		return ctx, sdk.WithStack(sdk.ErrUnauthorized)
	}
	return ctx, nil
}

func (s *Service) itemAccessMiddleware(ctx context.Context, w http.ResponseWriter, req *http.Request, rc *service.HandlerConfig) (context.Context, error) {
	ctx, end := telemetry.Span(ctx, "router.itemAccessMiddleware")
	defer end()

	vars := mux.Vars(req)
	itemTypeRaw, ok := vars["type"]
	if !ok {
		return ctx, sdk.WithStack(sdk.ErrUnauthorized)
	}

	itemType := sdk.CDNItemType(itemTypeRaw)
	if err := itemType.Validate(); err != nil {
		return ctx, sdk.NewErrorWithStack(err, sdk.ErrUnauthorized)
	}

	apiRef, ok := vars["apiRef"]
	if !ok {
		return ctx, sdk.WithStack(sdk.ErrUnauthorized)
	}

	item, err := item.LoadByAPIRefHashAndType(ctx, s.Mapper, s.mustDBWithCtx(ctx), apiRef, itemType)
	if err != nil {
		return ctx, sdk.NewErrorWithStack(err, sdk.ErrNotFound)
	}

	ctx = cdsclient.WithSessionBrowser(ctx, sdk.SessionBrowserFromCookies(req))
	return ctx, s.itemAccessCheck(ctx, req, *item)
}

func (s *Service) sessionID(ctx context.Context) string {
	iSessionID := ctx.Value(service.ContextSessionID)
	if iSessionID != nil {
		sessionID, ok := iSessionID.(string)
		if ok {
			return sessionID
		}
	}
	return ""
}

// sudoSession returns an error unless the session of the request acts as admin in the browser it comes from, and
// tracks the given admin action as sudo in the logs.
func (s *Service) sudoSession(ctx context.Context, r *http.Request, action string) error {
	sessionID := s.sessionID(ctx)
	data, err := s.Client.AuthSessionGet(cdsclient.WithSessionBrowser(ctx, sdk.SessionBrowserFromCookies(r)), sessionID)
	if err != nil {
		return err
	}
	u := data.Consumer.AuthConsumerUser.AuthentifiedUser
	if u == nil || data.Ring != sdk.UserRingAdmin {
		return sdk.WithStack(sdk.ErrUnauthorized)
	}

	ctx = context.WithValue(ctx, cdslog.Sudo, true)
	ctx = context.WithValue(ctx, cdslog.AuthSessionID, sessionID)
	ctx = context.WithValue(ctx, cdslog.AuthConsumerID, data.Consumer.ID)
	ctx = context.WithValue(ctx, cdslog.AuthUserID, u.ID)
	ctx = context.WithValue(ctx, cdslog.AuthUsername, u.Username)
	log.Info(ctx, "%s as admin", action)
	return nil
}

func (s *Service) itemAccessCheck(ctx context.Context, req *http.Request, item sdk.CDNItem) error {
	sessionID := s.sessionID(ctx)
	signature, err := s.verifySignatureFromRequest(ctx, req)

	if sessionID == "" && err != nil {
		log.ErrorWithStackTrace(ctx, err)
	}

	if sessionID == "" && signature == nil {
		return sdk.WithStack(sdk.ErrUnauthorized)
	}

	// The ring the browser chose changes what the session can access. An admin window can close at any time: an
	// access checked as admin is not kept.
	ring := cdsclient.SessionBrowserFromContext(ctx).Ring
	keepPermission := ring != sdk.UserRingAdmin
	keyPermissionForSession := cache.Key(keyPermission, string(item.Type), item.APIRefHash, sessionID, ring)
	if sessionID != "" && keepPermission {
		exists, err := s.Cache.Exist(keyPermissionForSession)
		if err != nil {
			return sdk.NewErrorWithStack(sdk.WrapError(err, "unable to check if permission %s exists", keyPermissionForSession), sdk.ErrUnauthorized)
		}
		if exists {
			return nil
		}
	}

	var projectKey string
	var workflowID int64
	switch item.Type {
	case sdk.CDNTypeItemStepLog, sdk.CDNTypeItemServiceLog:
		logRef, _ := item.GetCDNLogApiRef()
		projectKey = logRef.ProjectKey
		workflowID = logRef.WorkflowID
	case sdk.CDNTypeItemJobStepLog, sdk.CDNTypeItemServiceLogV2:
		logRef, _ := item.GetCDNLogApiRefV2()
		projectKey = logRef.ProjectKey
	case sdk.CDNTypeItemRunResult:
		artRef, _ := item.GetCDNRunResultApiRef()
		projectKey = artRef.ProjectKey
		workflowID = artRef.WorkflowID
	case sdk.CDNTypeItemWorkerCache:
		artRef, _ := item.GetCDNWorkerCacheApiRef()
		projectKey = artRef.ProjectKey
	case sdk.CDNTypeItemRunResultV2:
		artRef, _ := item.GetCDNRunResultApiRefV2()
		projectKey = artRef.ProjectKey
	case sdk.CDNTypeItemWorkerCacheV2:
		artRef, _ := item.GetCDNWorkerCacheApiRef()
		projectKey = artRef.ProjectKey
	default:
		return sdk.WrapError(sdk.ErrInvalidData, "wrong item type %s", item.Type)
	}

	switch item.Type {
	case sdk.CDNTypeItemRunResultV2:
		artRef, _ := item.GetCDNRunResultApiRefV2()
		if sessionID != "" {
			if err := s.Client.ProjectV2Access(ctx, projectKey, sessionID, sdk.CDNTypeItemRunResultV2); err != nil {
				return sdk.NewErrorWithStack(err, sdk.ErrNotFound)
			}
			return nil
		} else if signature != nil {
			// Any worker associated to the current workflow run can get all run results
			if artRef.ProjectKey == signature.ProjectKey &&
				artRef.WorkflowName == signature.WorkflowName &&
				artRef.RunID == signature.WorkflowRunID {
				return nil
			}
		}
		return sdk.WithStack(sdk.ErrNotFound)
	case sdk.CDNTypeItemStepLog, sdk.CDNTypeItemServiceLog, sdk.CDNTypeItemRunResult:
		if err := s.Client.WorkflowAccess(ctx, projectKey, workflowID, sessionID, item.Type); err != nil {
			return sdk.NewErrorWithStack(err, sdk.ErrNotFound)
		}
	case sdk.CDNTypeItemWorkerCacheV2:
		if sessionID != "" {
			if err := s.Client.ProjectV2Access(ctx, projectKey, sessionID, sdk.CDNTypeItemRunResultV2); err != nil {
				return sdk.NewErrorWithStack(err, sdk.ErrNotFound)
			}
			return nil
		} else if signature != nil {
			// Any worker associated to the current project can get the cache
			if projectKey == signature.ProjectKey {
				return nil
			}
		}
		return sdk.WithStack(sdk.ErrNotFound)
	case sdk.CDNTypeItemWorkerCache:
		if err := s.Client.ProjectAccess(ctx, projectKey, sessionID, item.Type); err != nil {
			return sdk.NewErrorWithStack(err, sdk.ErrNotFound)
		}
	case sdk.CDNTypeItemJobStepLog, sdk.CDNTypeItemServiceLogV2:
		if err := s.Client.HasProjectRole(ctx, projectKey, sessionID, sdk.ProjectRoleRead); err != nil {
			return sdk.NewErrorWithStack(err, sdk.ErrNotFound)
		}
	default:
		return sdk.WithStack(sdk.ErrNotFound)
	}

	if !keepPermission {
		return nil
	}
	if err := s.Cache.SetWithTTL(keyPermissionForSession, true, 3600); err != nil {
		return sdk.NewErrorWithStack(sdk.WrapError(err, "unable to store permission %s", keyPermissionForSession), sdk.ErrUnauthorized)
	}
	return nil
}
