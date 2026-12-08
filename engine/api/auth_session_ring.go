package api

import (
	"context"
	"net/http"
	"time"

	"github.com/rockbears/log"

	"github.com/ovh/cds/engine/api/authentication"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/engine/websocket"
	"github.com/ovh/cds/sdk"
	cdslog "github.com/ovh/cds/sdk/log"
)

// putAuthMeRingHandler sets the ring the current session acts with in this browser, see specs/session-ring.md.
func (api *API) putAuthMeRingHandler() service.Handler {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
		m := getAuthDriverManifest(ctx)
		c := getUserConsumer(ctx)
		s := getAuthSession(ctx)
		if m == nil || c == nil || s == nil {
			return sdk.WithStack(sdk.ErrUnauthorized)
		}
		if c.Type == sdk.ConsumerBuiltin || c.AuthConsumerUser.Service != nil || c.AuthConsumerUser.Worker != nil {
			return sdk.NewErrorFrom(sdk.ErrForbidden, "only signin sessions have a ring, builtin consumers act with their user's ring")
		}

		var req sdk.AuthSessionRingRequest
		if err := service.UnmarshalBody(r, &req); err != nil {
			return err
		}
		if !sdk.IsValidUserRing(req.Ring) {
			return sdk.NewErrorFrom(sdk.ErrWrongRequest, "invalid given ring")
		}
		if sdk.LowestUserRing(c.AuthConsumerUser.AuthentifiedUser.Ring, req.Ring) != req.Ring {
			return sdk.NewErrorFrom(sdk.ErrForbidden, "ring %s is above the user's ring", req.Ring)
		}
		if req.Ring == sdk.UserRingAdmin && m.SupportMFA {
			return sdk.NewErrorFrom(sdk.ErrForbidden, "raising a session to admin requires to validate MFA")
		}

		b := sdk.SessionBrowserFromCookies(r)
		if req.Ring == sdk.UserRingAdmin {
			if err := api.openSessionWindow(w, authentication.GrantAdmin, sdk.SessionAdminGrantCookie, s, b.AdminGrant); err != nil {
				return err
			}
		} else if err := api.closeSessionWindow(w, authentication.GrantAdmin, sdk.SessionAdminGrantCookie, b.AdminGrant); err != nil {
			return err
		}
		api.SetCookie(w, sdk.SessionRingCookie, req.Ring, s.ExpireAt, true)

		c.AuthConsumerUser.SessionRing = req.Ring
		trackSudo(ctx, w)
		log.Info(ctx, "session %s for consumer %s set to ring %s", s.ID, c.ID, req.Ring)

		return api.getAuthMe()(ctx, w, r)
	}
}

// signinSessionBrowser sets the ring and the MFA windows a signin opens in the browser, see specs/session-ring.md.
// A new session starts as USER with no window open, a step-up keeps what the browser already holds.
func (api *API) signinSessionBrowser(ctx context.Context, w http.ResponseWriter, r *http.Request, s *sdk.AuthSession, userRing string,
	m sdk.AuthDriverManifest, stepUp, mfa bool, askedRing string) error {
	b := sdk.SessionBrowserFromCookies(r)
	if !stepUp {
		if err := api.resetSessionBrowser(w, b); err != nil {
			return err
		}
		b = sdk.SessionBrowser{}
	}

	if mfa {
		if err := api.openSessionWindow(w, authentication.GrantMFA, sdk.SessionMFAGrantCookie, s, b.MFAGrant); err != nil {
			return err
		}
	}

	if askedRing == "" {
		return nil
	}
	ring := sdk.LowestUserRing(userRing, askedRing)
	if ring == sdk.UserRingAdmin {
		if m.SupportMFA && !mfa {
			log.Warn(ctx, "session %s not raised to ring %s, MFA was not validated", s.ID, ring)
			return nil
		}
		if err := api.openSessionWindow(w, authentication.GrantAdmin, sdk.SessionAdminGrantCookie, s, b.AdminGrant); err != nil {
			return err
		}
		service.SetTracker(w, cdslog.Sudo, true)
	}
	api.SetCookie(w, sdk.SessionRingCookie, ring, s.ExpireAt, true)
	log.Info(ctx, "session %s raised to ring %s (mfa: %t, step-up: %t)", s.ID, ring, mfa, stepUp)
	return nil
}

// resetSessionBrowser closes the MFA windows of the browser and drops its ring.
func (api *API) resetSessionBrowser(w http.ResponseWriter, b sdk.SessionBrowser) error {
	if err := api.closeSessionWindow(w, authentication.GrantMFA, sdk.SessionMFAGrantCookie, b.MFAGrant); err != nil {
		return err
	}
	if err := api.closeSessionWindow(w, authentication.GrantAdmin, sdk.SessionAdminGrantCookie, b.AdminGrant); err != nil {
		return err
	}
	api.UnsetCookie(w, sdk.SessionRingCookie, true)
	return nil
}

// websocketAdminWindowCheckInterval is how often a websocket of a session acting as admin checks its admin window.
var websocketAdminWindowCheckInterval = time.Minute

// closeWebsocketWithAdminWindow closes the websocket of a session acting as admin once its admin window closes, the
// browser reconnects with the ring it acts with then. The check does not keep the window open: an open websocket is
// not activity.
func (api *API) closeWebsocketWithAdminWindow(ctx context.Context, r *http.Request, wsClient websocket.Client) {
	c := getUserConsumer(ctx)
	s := getAuthSession(ctx)
	if c == nil || s == nil || c.AuthConsumerUser.SessionRing != sdk.UserRingAdmin {
		return
	}
	grantID := sdk.SessionBrowserFromCookies(r).AdminGrant
	api.GoRoutines.Exec(ctx, "websocket.adminWindow-"+wsClient.UUID(), func(ctx context.Context) {
		ticker := time.NewTicker(websocketAdminWindowCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				open, err := authentication.IsGrantOpen(api.Cache, authentication.GrantAdmin, grantID, s.ID)
				if err != nil {
					log.Error(ctx, "unable to check admin window of session %s: %v", s.ID, err)
				}
				if !open {
					log.Info(ctx, "closing websocket %s, the admin window of session %s is closed", wsClient.UUID(), s.ID)
					wsClient.Close()
					return
				}
			}
		}
	})
}

func (api *API) openSessionWindow(w http.ResponseWriter, purpose, cookie string, s *sdk.AuthSession, previousGrant string) error {
	if err := authentication.DeleteGrant(api.Cache, purpose, previousGrant); err != nil {
		return err
	}
	grantID, err := authentication.NewGrant(api.Cache, purpose, s.ID)
	if err != nil {
		return err
	}
	api.SetCookie(w, cookie, grantID, s.ExpireAt, true)
	return nil
}

func (api *API) closeSessionWindow(w http.ResponseWriter, purpose, cookie, grantID string) error {
	if err := authentication.DeleteGrant(api.Cache, purpose, grantID); err != nil {
		return err
	}
	api.UnsetCookie(w, cookie, true)
	return nil
}
