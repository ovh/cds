package api

import (
	"context"
	"net/http"

	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
)

func (api *API) maintenanceMiddleware(ctx context.Context, w http.ResponseWriter, req *http.Request, rc *service.HandlerConfig) (context.Context, error) {
	if api.Maintenance && !rc.MaintenanceAware && rc.Method != http.MethodGet {
		// The ring the user holds, not the one the session acts with, see specs/session-ring.md
		c := getUserConsumer(ctx)
		holdsMaintainer := c != nil && (c.AuthConsumerUser.AuthentifiedUser.Ring == sdk.UserRingMaintainer || c.AuthConsumerUser.AuthentifiedUser.Ring == sdk.UserRingAdmin)
		isAllowed := holdsMaintainer || isService(ctx) || isWorker(ctx) || getHatcheryConsumer(ctx) != nil || getWorker(ctx) != nil
		if !isAllowed {
			return ctx, sdk.WrapError(sdk.ErrServiceUnavailable, "CDS Maintenance ON")
		}
	}
	return ctx, nil
}
