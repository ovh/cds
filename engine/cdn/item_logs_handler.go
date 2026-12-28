package cdn

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	jwt "github.com/golang-jwt/jwt/v4"
	"github.com/gorilla/mux"
	"github.com/rockbears/log"

	"github.com/ovh/cds/engine/cdn/redis"
	"github.com/ovh/cds/engine/cdn/storage"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/engine/websocket"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient"
)

type WSLine struct {
	Number     int64  `json:"number"`
	Value      string `json:"value"`
	Since      int64  `json:"since,omitempty"`
	ApiRefHash string `json:"api_ref_hash"`
}

func (s *Service) getItemLogsStreamHandler() service.Handler {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
		c, err := websocket.Upgrader.Upgrade(w, r, nil)
		if err != nil {
			service.WriteError(ctx, w, r, sdk.NewErrorWithStack(err, sdk.ErrWebsocketUpgrade))
			return nil
		}
		defer c.Close() //nolint

		jwtToken := ctx.Value(service.ContextJWT).(*jwt.Token)
		claims := jwtToken.Claims.(*sdk.AuthSessionJWTClaims)
		sessionID := claims.StandardClaims.Id

		wsClient := websocket.NewClient(c)
		wsClientData := &websocketClientData{sessionID: sessionID}
		s.WSServer.AddClient(wsClient, wsClientData)
		defer s.WSServer.RemoveClient(wsClient.UUID())

		wsClient.OnMessage(func(m []byte) {
			var filter sdk.CDNStreamFilter
			if err := sdk.JSONUnmarshal(m, &filter); err != nil {
				ctx = sdk.ContextWithStacktrace(ctx, err)
				log.Warn(ctx, err.Error())
				return
			}

			// Load last running step
			var latestItemUnitID string
			if iu, err := storage.LoadLastLogItemUnitByNodeJobRunIDOrRunJobID(ctx, s.Mapper, s.mustDBWithCtx(ctx), s.Units.LogsBuffer().ID(), filter.JobRunID); err == nil {
				latestItemUnitID = iu.ID
			}

			if err := wsClientData.UpdateFilter(filter, latestItemUnitID); err != nil {
				ctx = sdk.ContextWithStacktrace(ctx, err)
				log.Warn(ctx, err.Error())
				return
			}
			// Trigger one update at routine startup
			wsClientData.TriggerUpdate()
		})

		ctx, cancel := context.WithCancel(s.Router.Background)
		ctx = context.WithValue(ctx, service.ContextSessionID, sessionID)
		ctx = cdsclient.WithSessionBrowser(ctx, sdk.SessionBrowserFromCookies(r))
		defer cancel()

		s.GoRoutines.Exec(ctx, "getItemLogsStreamHandler."+wsClient.UUID(), func(ctx context.Context) {
			log.Debug(ctx, "getItemLogsStreamHandler> start routine for client %s (session %s)", wsClient.UUID(), s.sessionID(ctx))

			// Create a ticker to periodically send logs if needed
			sendTicker := time.NewTicker(time.Millisecond * 100)
			defer sendTicker.Stop()
			for {
				select {
				case <-ctx.Done():
					log.Debug(ctx, "getItemLogsStreamHandler> stop routine for stream client %s", wsClient.UUID())
					return
				case <-sendTicker.C:
					if !wsClientData.ConsumeTrigger() {
						continue
					}
					if err := s.sendLogsToWSClient(ctx, wsClient, wsClientData); err != nil {
						log.Warn(ctx, "getItemLogsStreamHandler> can't send to client %s it will be removed: %+v", wsClient.UUID(), err)
						// Close the underlying connection so that Listen/ReadMessage unblocks
						// and the client can detect the disconnection and reconnect.
						c.Close() // nolint
						return
					}
				}
			}
		})

		if err := wsClient.Listen(ctx, s.GoRoutines); err != nil {
			return err
		}

		log.Debug(ctx, "getItemLogsStreamHandler> stop listening for client %s", wsClient.UUID())
		return nil
	}
}

func (s *Service) sendLogsToWSClient(ctx context.Context, wsClient websocket.Client, wsClientData *websocketClientData) error {
	wsClientData.mutexData.Lock()
	defer wsClientData.mutexData.Unlock()

	if wsClientData.itemFilter == nil {
		return nil
	}

	if wsClientData.itemUnitsData == nil {
		wsClientData.itemUnitsData = make(map[string]ItemUnitClientData)
	}

	for k := range wsClientData.itemUnitsData {
		if wsClientData.itemUnitsData[k].itemUnit == nil {
			iu, err := storage.LoadItemUnitByID(ctx, s.Mapper, s.mustDBWithCtx(ctx), k)
			if err != nil {
				return err
			}

			if err := s.itemAccessCheck(ctx, &http.Request{}, *iu.Item); err != nil {
				var projectKey, workflow string
				logRef, has := iu.Item.GetCDNLogApiRef()
				if has {
					projectKey = logRef.ProjectKey
					workflow = logRef.WorkflowName
				}
				return sdk.WrapError(err, "client %s can't access logs for workflow %s/%s", wsClient.UUID(), projectKey, workflow)
			}
			wsClientData.itemUnitsData[k] = ItemUnitClientData{
				itemUnit:            iu,
				scoreNextLineToSend: wsClientData.itemUnitsData[k].scoreNextLineToSend,
			}
		}

		if err := s.sendStepLog(ctx, wsClient, wsClientData, k); err != nil {
			return err
		}

	}
	return nil
}

func (s *Service) sendStepLog(ctx context.Context, wsClient websocket.Client, wsClientData *websocketClientData, mapIndex string) error {
	data := wsClientData.itemUnitsData[mapIndex]

	log.Debug(ctx, "getItemLogsStreamHandler> send log to client %s from %d", wsClient.UUID(), data.scoreNextLineToSend)
	rc, err := s.Units.LogsBuffer().NewAdvancedReader(ctx, *data.itemUnit, sdk.CDNReaderFormatJSON, data.scoreNextLineToSend, 100, 0)
	if err != nil {
		return err
	}
	defer rc.Close() // nolint
	buf := new(bytes.Buffer)
	if _, err := io.Copy(buf, rc); err != nil {
		return sdk.WrapError(err, "cannot copy data from reader to memory buffer")
	}
	var lines []redis.Line
	if err := sdk.JSONUnmarshal(buf.Bytes(), &lines); err != nil {
		return sdk.WrapError(err, "cannot unmarshal lines from buffer %v", buf.String())
	}

	log.Debug(ctx, "getItemLogsStreamHandler> iterate over %d lines to send for client %s", len(lines), wsClient.UUID())
	oldNextLineToSend := data.scoreNextLineToSend
	var linesSent int
	for i := range lines {
		if data.scoreNextLineToSend > 0 && data.scoreNextLineToSend != lines[i].Number {
			// Skip lines that don't match expected sequence instead of breaking,
			// to avoid stalling the stream when lines arrive out of order.
			continue
		}

		if err := wsClient.Send(WSLine{
			Number:     lines[i].Number,
			Value:      lines[i].Value,
			Since:      lines[i].Since,
			ApiRefHash: data.itemUnit.Item.APIRefHash,
		}); err != nil {
			return err
		}
		linesSent++
		if data.scoreNextLineToSend < 0 {
			data.scoreNextLineToSend = lines[i].Number + 1
		} else {
			data.scoreNextLineToSend++
		}
	}
	wsClientData.itemUnitsData[mapIndex] = data
	// Trigger another update if there are potentially more lines to read.
	// Also trigger if lines were available but none matched (gap detection),
	// so we retry on next tick rather than stalling forever.
	if linesSent > 1 && (oldNextLineToSend > 0 || int(data.scoreNextLineToSend-oldNextLineToSend) == linesSent) {
		wsClientData.TriggerUpdate()
	} else if len(lines) > 0 && linesSent == 0 {
		// Lines existed in buffer but none matched scoreNextLineToSend.
		// Jump to the first available line to recover from gaps.
		data.scoreNextLineToSend = lines[0].Number
		wsClientData.itemUnitsData[mapIndex] = data
		wsClientData.TriggerUpdate()
	}
	return nil
}

func (s *Service) getItemsAllLogsLinesHandler() service.Handler {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
		vars := mux.Vars(r)
		itemType := sdk.CDNItemType(vars["type"])
		if !itemType.IsLog() {
			return sdk.NewErrorFrom(sdk.ErrWrongRequest, "invalid item log type")
		}
		refsHash := r.URL.Query()["apiRefHash"]

		resp := make([]sdk.CDNLogsLines, 0)

		for _, hash := range refsHash {
			linesCount, err := s.getItemLogLinesCount(ctx, itemType, hash)
			if err != nil && !sdk.ErrorIs(err, sdk.ErrNotFound) {
				return err
			}
			if err != nil && sdk.ErrorIs(err, sdk.ErrNotFound) {
				break
			}
			resp = append(resp, sdk.CDNLogsLines{APIRef: hash, LinesCount: linesCount})
		}
		return service.WriteJSON(w, resp, http.StatusOK)
	}
}

func (s *Service) getItemLogsLinesHandler() service.Handler {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
		vars := mux.Vars(r)
		itemType := sdk.CDNItemType(vars["type"])
		if !itemType.IsLog() {
			return sdk.NewErrorFrom(sdk.ErrWrongRequest, "invalid item log type")
		}

		apiRef := vars["apiRef"]

		opts := getItemLogOptions{
			format:      sdk.CDNReaderFormatJSON,
			from:        service.FormInt64(r, "offset"), // offset can be lower than 0 if we want the n last lines
			size:        service.FormUInt(r, "limit"),
			sort:        service.FormInt64(r, "sort"), // < 0 for latest logs first, >= 0 for older logs first
			cacheClean:  service.FormBool(r, "cacheClean"),
			cacheSource: r.FormValue("cacheSource"),
		}

		// Only admin can use the parameter 'cacheRefresh*'
		if opts.cacheClean || opts.cacheSource != "" {
			if err := s.sudoSession(ctx, r, fmt.Sprintf("reading log lines of item %s/%s (cache clean: %t, cache source: %q)", itemType, apiRef, opts.cacheClean, opts.cacheSource)); err != nil {
				return err
			}
		}

		_, linesCount, rc, _, err := s.getItemLogValue(ctx, itemType, apiRef, opts)
		if err != nil {
			return err
		}
		if rc == nil {
			return sdk.WrapError(sdk.ErrNotFound, "no storage found that contains given item %s", apiRef)
		}

		w.Header().Add("X-Total-Count", fmt.Sprintf("%d", linesCount))

		return service.Write(w, rc, http.StatusOK, "application/json")
	}
}
