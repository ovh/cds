package authentication

import (
	"time"

	"github.com/ovh/cds/engine/cache"
	"github.com/ovh/cds/sdk"
)

// Windows a session opens in one browser, see specs/session-ring.md. A grant id is only kept in a cookie of the
// browser that opened it: the same session used from elsewhere has no window open.
const (
	GrantMFA      = "mfa"
	GrantAdmin    = "admin"
	GrantDuration = 15 * time.Minute
)

func grantKey(purpose, grantID string) string {
	return cache.Key("api", "session", "grant", purpose, grantID)
}

// NewGrant opens a window of given purpose for a session and returns the grant id.
func NewGrant(store cache.Store, purpose, sessionID string) (string, error) {
	grantID := sdk.UUID()
	if err := store.SetWithDuration(grantKey(purpose, grantID), sessionID, GrantDuration); err != nil {
		return "", sdk.WithStack(err)
	}
	return grantID, nil
}

// IsGrantOpen returns if the window of given grant is open for the session, without keeping it open.
func IsGrantOpen(store cache.Store, purpose, grantID, sessionID string) (bool, error) {
	if grantID == "" {
		return false, nil
	}
	var grantSessionID string
	found, err := store.Get(grantKey(purpose, grantID), &grantSessionID)
	if err != nil {
		return false, sdk.WithStack(err)
	}
	return found && grantSessionID == sessionID, nil
}

// CheckGrant returns if the window of given grant is open for the session, and keeps it open while it is used.
func CheckGrant(store cache.Store, purpose, grantID, sessionID string) (bool, error) {
	open, err := IsGrantOpen(store, purpose, grantID, sessionID)
	if err != nil || !open {
		return false, err
	}
	return true, sdk.WithStack(store.SetWithDuration(grantKey(purpose, grantID), sessionID, GrantDuration))
}

// DeleteGrant closes the window of given grant.
func DeleteGrant(store cache.Store, purpose, grantID string) error {
	if grantID == "" {
		return nil
	}
	return sdk.WithStack(store.Delete(grantKey(purpose, grantID)))
}
