package api

import (
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-gorp/gorp"
	"github.com/rockbears/log"

	"github.com/ovh/cds/engine/api/group"
	"github.com/ovh/cds/engine/api/permission"
	"github.com/ovh/cds/engine/cache"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/engine/websocket"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/telemetry"
)

type websocketServer struct {
	server     *websocket.Server
	mutex      sync.RWMutex
	clientData map[string]*websocketClientData
}

func (s *websocketServer) AddClient(c websocket.Client, data *websocketClientData) {
	s.server.AddClient(c)
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.clientData[c.UUID()] = data
}

func (s *websocketServer) RemoveClient(uuid string) {
	s.server.RemoveClient(uuid)
	s.mutex.Lock()
	defer s.mutex.Unlock()
	delete(s.clientData, uuid)
}

func (s *websocketServer) GetClientData(uuid string) *websocketClientData {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	data, ok := s.clientData[uuid]
	if !ok {
		return nil
	}
	return data
}

type webSocketFilters []sdk.WebsocketFilter

func (f webSocketFilters) HasOneKey(keys ...string) (found bool, needPostCheck bool) {
	for i := range keys {
		for _, filter := range f {
			if keys[i] == filter.Key() {
				found = true
				switch filter.Type {
				case sdk.WebsocketFilterTypeGlobal, sdk.WebsocketFilterTypeQueue, sdk.WebsocketFilterTypeDryRunRetentionWorkflow:
					needPostCheck = true
				}
				// If we found a filter that don't need to check permission we can return directly
				// If not we will check if another filter match the given keys, this will prevent from checking permission if not needed
				if !needPostCheck {
					return
				}
			}
		}
	}
	return
}

type websocketClientData struct {
	AuthConsumer  sdk.AuthUserConsumer
	mutex         sync.Mutex
	filters       webSocketFilters
	isSharedInfra bool
}

func (c *websocketClientData) updateEventFilters(ctx context.Context, db gorp.SqlExecutor, msg []byte) error {
	var fs []sdk.WebsocketFilter

	var f sdk.WebsocketFilter
	if err := sdk.JSONUnmarshal(msg, &f); err == nil {
		fs = []sdk.WebsocketFilter{f}
	} else {
		if err := sdk.JSONUnmarshal(msg, &fs); err != nil {
			return sdk.WrapError(err, "cannot unmarshal websocket input message")
		}
	}

	var isMaintainer = c.AuthConsumer.Maintainer() || c.AuthConsumer.Admin()
	var isHatchery = c.AuthConsumer.AuthConsumerUser.Service != nil && c.AuthConsumer.AuthConsumerUser.Service.Type == sdk.TypeHatchery
	var isHatcheryWithGroups = isHatchery && len(c.AuthConsumer.AuthConsumerUser.GroupIDs) > 0

	// Check validity of given filters
	for _, f := range fs {
		if err := f.IsValid(); err != nil {
			return err
		}
		switch f.Type {
		case sdk.WebsocketFilterTypeProject,
			sdk.WebsocketFilterTypeApplication,
			sdk.WebsocketFilterTypePipeline,
			sdk.WebsocketFilterTypeEnvironment,
			sdk.WebsocketFilterTypeOperation:
			if isMaintainer && !isHatcheryWithGroups {
				continue
			}
			perms, err := permission.LoadProjectMaxLevelPermission(ctx, db, []string{f.ProjectKey}, c.AuthConsumer.GetGroupIDs())
			if err != nil {
				return err
			}
			maxLevelPermission := perms.Level(f.ProjectKey)
			if maxLevelPermission < sdk.PermissionRead {
				return sdk.WithStack(sdk.ErrForbidden)
			}
		case sdk.WebsocketFilterTypeWorkflow,
			sdk.WebsocketFilterTypeWorkflowRun,
			sdk.WebsocketFilterTypeWorkflowNodeRun,
			sdk.WebsocketFilterTypeAscodeEvent,
			sdk.WebsocketFilterTypeDryRunRetentionWorkflow:
			if isMaintainer && !isHatcheryWithGroups {
				continue
			}
			perms, err := permission.LoadWorkflowMaxLevelPermission(ctx, db, f.ProjectKey, []string{f.WorkflowName}, c.AuthConsumer.GetGroupIDs())
			if err != nil {
				return err
			}
			maxLevelPermission := perms.Level(f.WorkflowName)
			if maxLevelPermission < sdk.PermissionRead {
				return sdk.WithStack(sdk.ErrForbidden)
			}
		}
	}

	// Update client filters
	c.mutex.Lock()
	c.filters = fs
	c.mutex.Unlock()

	return nil
}

// We need to check permission for some kind of events, when permission can't be verified at filter subscription.
func (c *websocketClientData) eventPostCheck(ctx context.Context, db gorp.SqlExecutor, cache cache.Store, event sdk.Event) (bool, error) {
	var isMaintainer = c.AuthConsumer.Maintainer()
	var isHatchery = c.AuthConsumer.AuthConsumerUser.Service != nil && c.AuthConsumer.AuthConsumerUser.Service.Type == sdk.TypeHatchery
	var isHatcheryWithGroups = isHatchery && len(c.AuthConsumer.AuthConsumerUser.GroupIDs) > 0

	if strings.HasPrefix(event.EventType, "sdk.EventRetentionWorkflowDryRun") {
		return event.Username == c.AuthConsumer.AuthConsumerUser.AuthentifiedUser.Username, nil
	}

	if event.EventType == fmt.Sprintf("%T", sdk.EventRunWorkflow{}) || event.EventType == fmt.Sprintf("%T", sdk.EventRunWorkflowJob{}) {
		// We need to check the permission on project here
		if isMaintainer && !isHatcheryWithGroups {
			return true, nil
		}
		if isHatchery && event.Status != sdk.StatusWaiting {
			return false, nil
		}

		if isHatchery && event.EventType == fmt.Sprintf("%T", sdk.EventRunWorkflowJob{}) {
			var hatcheryType string
			for _, f := range c.filters {
				if f.HatcheryType != "" {
					hatcheryType = f.HatcheryType
				}
			}
			if event.ModelType != "" && event.ModelType != hatcheryType {
				return false, nil
			}

			ignoreJobWithNoRegion := false
			if c.AuthConsumer.AuthConsumerUser.Service.IgnoreJobWithNoRegion != nil {
				ignoreJobWithNoRegion = *c.AuthConsumer.AuthConsumerUser.Service.IgnoreJobWithNoRegion
			}

			var region = ""
			if c.AuthConsumer.AuthConsumerUser.Service.Region != nil {
				region = *c.AuthConsumer.AuthConsumerUser.Service.Region
			}

			regCond := event.Region == region || (event.Region == "" && !ignoreJobWithNoRegion)

			if !regCond {
				return false, nil
			}

			if isHatchery && c.isSharedInfra {
				return true, nil
			}
		}

		// We search permission from database to allow events for project created after websocket init to be retuned.
		// As the AuthUserConsumer group list is not updated, events for project where a group will be added after websocket
		// init will not be returned until socket reconnection.
		perms, err := permission.LoadWorkflowMaxLevelPermission(ctx, db, event.ProjectKey, []string{event.WorkflowName}, c.AuthConsumer.GetGroupIDs())
		if err != nil {
			return false, err
		}
		return perms.Level(event.WorkflowName) >= sdk.PermissionRead, nil
	}

	return true, nil
}

func (a *API) initWebsocket(pubSubKey string) error {
	log.Info(a.Router.Background, "Initializing WS server")
	a.WSServer = &websocketServer{
		server:     websocket.NewServer(),
		clientData: make(map[string]*websocketClientData),
	}
	// See initWebsocketV2: the ticker is created by the goroutine reading it, so that its stop is not
	// deferred to the return of this function.
	a.GoRoutines.Run(a.Router.Background, "api.InitRouter.WSServer", func(ctx context.Context) {
		tickerMetrics := time.NewTicker(10 * time.Second)
		defer tickerMetrics.Stop()
		for {
			select {
			case <-tickerMetrics.C:
				telemetry.Record(a.Router.Background, WebSocketClients, int64(len(a.WSServer.server.ClientIDs())))
			case <-ctx.Done():
				telemetry.Record(a.Router.Background, WebSocketClients, 0)
				return
			}
		}
	})

	log.Info(a.Router.Background, "Initializing WS events broker")
	pubSub, err := a.Cache.Subscribe(pubSubKey)
	if err != nil {
		return sdk.WrapError(err, "unable to subscribe to %s", pubSubKey)
	}
	a.WSBroker = websocket.NewBroker()
	a.WSBroker.OnMessage(func(m []byte) {
		telemetry.Record(a.Router.Background, WebSocketEvents, 1)

		var e sdk.Event
		if err := sdk.JSONUnmarshal(m, &e); err != nil {
			err = sdk.WrapError(err, "cannot parse event from WS broker")
			ctx := sdk.ContextWithStacktrace(context.TODO(), err)
			log.Warn(ctx, err.Error())
			return
		}

		a.websocketOnMessage(e)
	})
	a.WSBroker.Init(a.Router.Background, a.GoRoutines, pubSub)
	return nil
}

func (a *API) getWebsocketHandler() service.Handler {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request) (err error) {
		c, err := websocket.Upgrader.Upgrade(w, r, nil)
		if err != nil {
			service.WriteError(ctx, w, r, sdk.NewErrorWithStack(err, sdk.ErrWebsocketUpgrade))
			return nil
		}
		defer c.Close()

		ctx, cancel := context.WithCancel(ctx)
		defer cancel()

		uc := getUserConsumer(ctx)

		wsClient := websocket.NewClient(c)
		wsClientData := &websocketClientData{
			AuthConsumer: *uc,
		}
		if uc != nil && len(uc.AuthConsumerUser.GroupIDs) == 1 {
			sharedInfraGroup, err := group.LoadByName(ctx, a.mustDBWithCtx(ctx), sdk.SharedInfraGroupName)
			if err != nil {
				return err
			}
			if sharedInfraGroup.ID == uc.AuthConsumerUser.GroupIDs[0] {
				wsClientData.isSharedInfra = true
			}
		}

		wsClient.OnMessage(func(m []byte) {
			if err := wsClientData.updateEventFilters(ctx, a.mustDBWithCtx(ctx), m); err != nil {
				err = sdk.WithStack(err)
				ctx = sdk.ContextWithStacktrace(ctx, err)
				log.Warn(ctx, err.Error())
				wsClient.Send(sdk.WebsocketEvent{Status: "KO", Error: sdk.Cause(err).Error()})
			}
		})

		a.WSServer.AddClient(wsClient, wsClientData)
		defer a.WSServer.RemoveClient(wsClient.UUID())

		a.closeWebsocketWithAdminWindow(ctx, r, wsClient)

		return wsClient.Listen(ctx, a.GoRoutines)
	}
}

func (a *API) websocketOnMessage(e sdk.Event) {
	eventKeys := a.websocketComputeEventKeys(e)
	if len(eventKeys) == 0 {
		return
	}

	clientIDs := a.WSServer.server.ClientIDs()
	// Randomize the order of client to prevent the old client to always received new events in priority
	rand.Shuffle(len(clientIDs), func(i, j int) { clientIDs[i], clientIDs[j] = clientIDs[j], clientIDs[i] })

	telemetry.Record(a.Router.Background, WebSocketFanoutConsidered, int64(len(clientIDs)))

	for _, id := range clientIDs {
		// Copy idx for goroutine
		clientID := id

		// Send the event to the client websocket within a goroutine
		a.GoRoutines.Exec(context.Background(), "websocket-"+clientID, func(ctx context.Context) {
			c := a.WSServer.GetClientData(clientID)
			if c == nil {
				return
			}

			c.mutex.Lock()
			found, needPostCheck := c.filters.HasOneKey(eventKeys...)
			c.mutex.Unlock()

			if !found {
				return
			}
			telemetry.Record(a.Router.Background, WebSocketFanoutMatched, 1)

			if needPostCheck {
				allowed, err := c.eventPostCheck(ctx, a.mustDBWithCtx(ctx), a.Cache, e)
				if err != nil {
					err = sdk.WrapError(err, "unable to validate event post check for client %s with consumer id: %s", clientID, c.AuthConsumer.ID)
					ctx = sdk.ContextWithStacktrace(ctx, err)
					log.Error(ctx, err.Error())
					return
				}
				if !allowed {
					return
				}
			}
			log.Debug(ctx, "api.websocketOnMessage> send data to client %s for user %s", clientID, c.AuthConsumer.GetUsername())
			if err := a.WSServer.server.SendToClient(clientID, sdk.WebsocketEvent{
				Status: "OK",
				Event:  e,
			}); err != nil {
				log.Debug(ctx, "websocketOnMessage> can't send to client %s it will be removed: %+v", clientID, err)
				a.WSServer.RemoveClient(clientID)
			}
		})
	}
}

// This func will compute all the filter keys that match a given event.
func (a *API) websocketComputeEventKeys(event sdk.Event) []string {
	// Compute required filter(s) key for given event
	var keys []string

	// Event that match global filter
	if event.EventType == fmt.Sprintf("%T", sdk.EventFake{}) {
		keys = append(keys, sdk.WebsocketFilter{
			Type: sdk.WebsocketFilterTypeGlobal,
		}.Key())
	}
	if event.EventType == fmt.Sprintf("%T", sdk.EventMaintenance{}) {
		keys = append(keys, sdk.WebsocketFilter{
			Type: sdk.WebsocketFilterTypeGlobal,
		}.Key())
	}
	// Event that match project filter
	if strings.HasPrefix(event.EventType, "sdk.EventProject") {
		keys = append(keys, sdk.WebsocketFilter{
			Type:       sdk.WebsocketFilterTypeProject,
			ProjectKey: event.ProjectKey,
		}.Key())
	}
	// Event that match Purge Filter
	if strings.HasPrefix(event.EventType, "sdk.EventRetentionWorkflowDryRun") {
		keys = append(keys, sdk.WebsocketFilter{
			Type:         sdk.WebsocketFilterTypeDryRunRetentionWorkflow,
			ProjectKey:   event.ProjectKey,
			WorkflowName: event.WorkflowName,
		}.Key())
	}
	// Event that match workflow filter
	if strings.HasPrefix(event.EventType, "sdk.EventWorkflow") || event.EventType == fmt.Sprintf("%T", sdk.EventRunWorkflow{}) {
		keys = append(keys, sdk.WebsocketFilter{
			Type:         sdk.WebsocketFilterTypeWorkflow,
			ProjectKey:   event.ProjectKey,
			WorkflowName: event.WorkflowName,
		}.Key())
	}
	// Event that match workflow run filter
	if event.EventType == fmt.Sprintf("%T", sdk.EventRunWorkflow{}) {
		keys = append(keys, sdk.WebsocketFilter{
			Type:              sdk.WebsocketFilterTypeWorkflowRun,
			ProjectKey:        event.ProjectKey,
			WorkflowName:      event.WorkflowName,
			WorkflowRunNumber: event.WorkflowRunNum,
		}.Key())
	}
	if event.EventType == fmt.Sprintf("%T", sdk.EventRunWorkflowNode{}) {
		keys = append(keys, sdk.WebsocketFilter{
			Type:              sdk.WebsocketFilterTypeWorkflowRun,
			ProjectKey:        event.ProjectKey,
			WorkflowName:      event.WorkflowName,
			WorkflowRunNumber: event.WorkflowRunNum,
		}.Key())
	}
	// Event that match workflow node run filter
	if event.EventType == fmt.Sprintf("%T", sdk.EventRunWorkflowNode{}) {
		keys = append(keys, sdk.WebsocketFilter{
			Type:              sdk.WebsocketFilterTypeWorkflowNodeRun,
			ProjectKey:        event.ProjectKey,
			WorkflowName:      event.WorkflowName,
			WorkflowNodeRunID: event.WorkflowNodeRunID,
		}.Key())
	}
	// Event that match pipeline filter
	if strings.HasPrefix(event.EventType, "sdk.EventPipeline") {
		keys = append(keys, sdk.WebsocketFilter{
			Type:         sdk.WebsocketFilterTypePipeline,
			ProjectKey:   event.ProjectKey,
			PipelineName: event.PipelineName,
		}.Key())
	}
	// Event that match application filter
	if strings.HasPrefix(event.EventType, "sdk.EventApplication") {
		keys = append(keys, sdk.WebsocketFilter{
			Type:            sdk.WebsocketFilterTypeApplication,
			ProjectKey:      event.ProjectKey,
			ApplicationName: event.ApplicationName,
		}.Key())
	}
	// Event that match environment filter
	if strings.HasPrefix(event.EventType, "sdk.EventEnvironment") {
		keys = append(keys, sdk.WebsocketFilter{
			Type:            sdk.WebsocketFilterTypeEnvironment,
			ProjectKey:      event.ProjectKey,
			EnvironmentName: event.EnvironmentName,
		}.Key())
	}
	// Event that match queue filter
	if event.EventType == fmt.Sprintf("%T", sdk.EventRunWorkflowJob{}) {
		keys = append(keys, sdk.WebsocketFilter{
			Type: sdk.WebsocketFilterTypeQueue,
		}.Key())
	}
	// Event that match operation filter
	if event.EventType == fmt.Sprintf("%T", sdk.EventOperation{}) {
		keys = append(keys, sdk.WebsocketFilter{
			Type:          sdk.WebsocketFilterTypeOperation,
			ProjectKey:    event.ProjectKey,
			OperationUUID: event.OperationUUID,
		}.Key())
	}
	// Event that match as code event filter
	if event.EventType == fmt.Sprintf("%T", sdk.EventAsCodeEvent{}) {
		keys = append(keys, sdk.WebsocketFilter{
			Type:         sdk.WebsocketFilterTypeAscodeEvent,
			ProjectKey:   event.ProjectKey,
			WorkflowName: event.WorkflowName,
		}.Key())
	}

	return keys
}
