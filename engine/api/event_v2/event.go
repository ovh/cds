package event_v2

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"text/template"
	"time"

	"github.com/go-gorp/gorp"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient"
	"github.com/ovh/cds/sdk/interpolate"
	cdslog "github.com/ovh/cds/sdk/log"
	"github.com/ovh/cds/sdk/telemetry"
	"github.com/rockbears/log"

	"github.com/ovh/cds/engine/api/notification_v2"
	"github.com/ovh/cds/engine/api/repositoriesmanager"
	"github.com/ovh/cds/engine/api/services"
	"github.com/ovh/cds/engine/api/workflow_v2"
	"github.com/ovh/cds/engine/cache"
	"github.com/ovh/cds/engine/gorpmapper"
)

const (
	eventQueue      = "events_v2"
	EventUIWS       = "event:ui"
	EventHatcheryWS = "event:run:job"

	ConsumerElasticsearch         = "elasticsearch"
	ConsumerWebsockets            = "websockets"
	ConsumerProjectNotifications  = "project_notifications"
	ConsumerWorkflowNotifications = "workflow_notifications"
)

// Consumers each read their own queue, so that a slow one only delays its own events.
var Consumers = []string{ConsumerElasticsearch, ConsumerWebsockets, ConsumerProjectNotifications, ConsumerWorkflowNotifications}

var httpClient = cdsclient.NewHTTPClient(10*time.Second, false)

// Enqueue event into cache
func publish(ctx context.Context, store cache.Store, event interface{}) {
	if err := store.Enqueue(eventQueue, event); err != nil {
		log.Error(ctx, "EventV2.publish: %s", err)
		return
	}
}

// Dequeue runs in a goroutine and hands each published event to the queue of every consumer it concerns.
// maxElasticsearchQueue bounds what an OpenSearch outage piles up in redis, 0 for no bound: indexing is
// the one consumer whose events can be dropped.
func Dequeue(ctx context.Context, store cache.Store, maxElasticsearchQueue int64) {
	for {
		if err := ctx.Err(); err != nil {
			ctx := sdk.ContextWithStacktrace(ctx, err)
			log.Error(ctx, "EventV2.DequeueEvent> Exiting: %v", err)
			return
		}
		var event sdk.FullEventV2
		// Only moves events between redis lists: a short tick keeps it far above what the consumers handle.
		if err := store.DequeueWithContext(ctx, eventQueue, 10*time.Millisecond, &event); err != nil {
			ctx := sdk.ContextWithStacktrace(ctx, err)
			log.Error(ctx, "EventV2.DequeueEvent> store.DequeueWithContext err: %v", err)
			continue
		}
		dispatch(ctx, store, event, maxElasticsearchQueue)
	}
}

func dispatch(ctx context.Context, store cache.Store, event sdk.FullEventV2, maxElasticsearchQueue int64) {
	enqueue := func(consumer string, e sdk.FullEventV2) {
		if err := store.Enqueue(eventQueue+":"+consumer, e); err != nil {
			log.Error(ctx, "EventV2.dispatch: %s: %v", consumer, err)
		}
	}
	if event.ProjectKey != "" && (event.Type == sdk.EventRunEnded || event.Type == sdk.EventRunBuilding || event.Type == sdk.EventRunRestart) {
		enqueue(ConsumerWorkflowNotifications, event)
	}
	enqueue(ConsumerWebsockets, event)
	if event.ProjectKey != "" {
		enqueue(ConsumerProjectNotifications, event)
	}
	if !isProgressOnly(event) {
		full := false
		if maxElasticsearchQueue > 0 {
			n, err := store.QueueLen(eventQueue + ":" + ConsumerElasticsearch)
			full = err == nil && int64(n) >= maxElasticsearchQueue
		}
		if full {
			telemetry.Record(telemetry.ContextWithTag(ctx, tagConsumer, ConsumerElasticsearch), metricDropped, 1)
		} else {
			event.Payload = nil
			enqueue(ConsumerElasticsearch, event)
		}
	}
}

// Consume runs in a goroutine and hands the events of the queue of a consumer to it, one at a time.
func Consume(ctx context.Context, db *gorp.DbMap, store cache.Store, consumer string, cdsUIURL string) {
	ctx = telemetry.ContextWithTag(ctx, tagConsumer, consumer)
	for {
		if err := ctx.Err(); err != nil {
			ctx := sdk.ContextWithStacktrace(ctx, err)
			log.Error(ctx, "EventV2.Consume> %s exiting: %v", consumer, err)
			return
		}
		var event sdk.FullEventV2
		if err := store.DequeueWithContext(ctx, eventQueue+":"+consumer, 50*time.Millisecond, &event); err != nil {
			ctx := sdk.ContextWithStacktrace(ctx, err)
			log.Error(ctx, "EventV2.Consume> %s: store.DequeueWithContext err: %v", consumer, err)
			continue
		}
		if !event.Timestamp.IsZero() {
			telemetry.RecordFloat64(ctx, metricEventAge, time.Since(event.Timestamp).Seconds())
		}

		start := time.Now()
		switch consumer {
		case ConsumerElasticsearch:
			if err := pushToElasticSearch(ctx, db, event); err != nil {
				log.Error(ctx, "EventV2.pushToElasticSearch: %v", err)
			}
		case ConsumerWebsockets:
			pushToWebsockets(ctx, store, event)
		case ConsumerProjectNotifications:
			if err := pushNotifications(ctx, db, event); err != nil {
				log.Error(ctx, "EventV2.pushNotifications: %v", err)
			}
		case ConsumerWorkflowNotifications:
			ctx := context.WithValue(ctx, cdslog.Project, event.ProjectKey)
			ctx = context.WithValue(ctx, cdslog.VCSServer, event.VCSName)
			ctx = context.WithValue(ctx, cdslog.Repository, event.Repository)
			ctx = context.WithValue(ctx, cdslog.Workflow, event.Workflow)
			ctx = context.WithValue(ctx, cdslog.WorkflowRunID, event.WorkflowRunID)
			if err := workflowNotifications(ctx, db, store, event, cdsUIURL); err != nil {
				ctx := log.ContextWithStackTrace(ctx, err)
				log.Error(ctx, "EventV2.workflowNotifications: %v", err)
			}
		}
		telemetry.RecordFloat64(ctx, metricConsumerDuration, time.Since(start).Seconds())
	}
}

func pushToWebsockets(ctx context.Context, store cache.Store, event sdk.FullEventV2) {
	msg, err := json.Marshal(event)
	if err != nil {
		log.Error(ctx, "EventV2.pushToWebsockets: unable to marshal event: %v", err)
		return
	}
	if err := store.Publish(ctx, EventUIWS, string(msg)); err != nil {
		log.Error(ctx, "EventV2.pushToWebsockets: ui: %v", err)
	}

	if event.Type == sdk.EventRunJobEnqueued {
		if err := store.Publish(ctx, EventHatcheryWS, string(msg)); err != nil {
			log.Error(ctx, "EventV2.pushToWebsockets: hatchery: %v", err)
		}
	}
}

func workflowNotifications(ctx context.Context, db *gorp.DbMap, store cache.Store, event sdk.FullEventV2, cdsUIURL string) error {
	if event.ProjectKey == "" {
		return nil
	}

	// A restart puts the run back to building: the VCS must be reset from the final status of the previous attempt
	if event.Type != sdk.EventRunEnded && event.Type != sdk.EventRunBuilding && event.Type != sdk.EventRunRestart {
		return nil
	}

	//event.Payload contains a EventWorkflowRunPayload
	var run sdk.EventWorkflowRunPayload
	if err := json.Unmarshal(event.Payload, &run); err != nil {
		return sdk.WrapError(err, "cannot read payload for type %q", event.Type)
	}

	// send the build status on run start, restart and end
	vcsClient, err := repositoriesmanager.AuthorizedClient(ctx, db, store, event.ProjectKey, event.VCSName)
	if err != nil {
		telemetry.Record(telemetry.ContextWithTag(ctx, tagEventType, event.Type, tagResult, "error"), metricBuildStatuses, 1)
		return sdk.WrapError(err, "can't get AuthorizedClient for %v/%v", event.ProjectKey, event.VCSName)
	}

	title := fmt.Sprintf("%s-%s", event.ProjectKey, run.WorkflowName)
	description := run.WorkflowName + ":" + string(run.Status)
	if run.WorkflowData.Workflow.CommitStatus != nil {
		if run.WorkflowData.Workflow.CommitStatus.Title != "" {
			title = run.WorkflowData.Workflow.CommitStatus.Title
		}
		if run.WorkflowData.Workflow.CommitStatus.Description != "" {
			description = run.WorkflowData.Workflow.CommitStatus.Description
		}
	}

	buildStatus := sdk.VCSBuildStatus{
		Title:              title,
		Description:        description,
		URLCDS:             fmt.Sprintf("%s/project/%s/run/%s", cdsUIURL, event.ProjectKey, event.WorkflowRunID),
		Context:            fmt.Sprintf("%s-%s", event.ProjectKey, run.WorkflowName),
		Status:             vcsBuildStatus(run.Status),
		RepositoryFullname: event.RepositoryOrigin,
		GitHash:            run.Contexts.Git.Sha,
	}
	if buildStatus.RepositoryFullname == "" {
		buildStatus.RepositoryFullname = event.Repository
	}

	log.Info(ctx, "send build status on repo %s for ref %s on commit %s", run.Contexts.Git.Repository, run.Contexts.Git.Ref, run.Contexts.Git.Sha)
	err = vcsClient.SetStatus(ctx, buildStatus)
	// A VCS server failing for a moment must not leave the commit without its status; a refusal would only be refused again.
	for _, delay := range []time.Duration{time.Second, 5 * time.Second} {
		if err == nil || sdk.ExtractHTTPError(err).Status < http.StatusInternalServerError {
			break
		}
		log.Warn(ctx, "unable to send the build status, retrying in %s: %v", delay, err)
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
		err = vcsClient.SetStatus(ctx, buildStatus)
	}
	if err != nil {
		telemetry.Record(telemetry.ContextWithTag(ctx, tagEventType, event.Type, tagResult, "error"), metricBuildStatuses, 1)
		return sdk.WrapError(err, "can't send the build status for %v/%v", event.ProjectKey, event.VCSName)
	}
	telemetry.Record(telemetry.ContextWithTag(ctx, tagEventType, event.Type, tagResult, "sent"), metricBuildStatuses, 1)

	if event.Type != sdk.EventRunEnded {
		return nil
	}

	if run.WorkflowData.Workflow.On == nil {
		return nil
	}

	if run.WorkflowData.Workflow.On.PullRequest != nil {
		if run.WorkflowData.Workflow.On.PullRequest.Comment != "" && run.Contexts.Git.PullRequestID != 0 {

			err := sendVCSPullRequestComment(ctx, db, vcsClient, run, run.WorkflowData.Workflow.On.PullRequest.Comment)
			if err != nil {
				return sdk.WrapError(err, "can't send the pull-request comment for %v/%v", event.ProjectKey, event.VCSName)
			}
		}
	}

	if run.WorkflowData.Workflow.On.PullRequestComment != nil {
		if run.WorkflowData.Workflow.On.PullRequestComment.Comment != "" && run.Contexts.Git.PullRequestID != 0 {
			err := sendVCSPullRequestComment(ctx, db, vcsClient, run, run.WorkflowData.Workflow.On.PullRequestComment.Comment)
			if err != nil {
				return sdk.WrapError(err, "can't send the pull-request comment for %v/%v", event.ProjectKey, event.VCSName)
			}
		}
	}

	return nil
}

// vcsBuildStatus maps a run status to the build status sent to the VCS: a run that is not terminated yet
// (crafting, blocked by its concurrency, building) is reported as building, whatever its internal state.
func vcsBuildStatus(status sdk.V2WorkflowRunStatus) string {
	if !status.IsTerminated() {
		return sdk.StatusBuilding
	}
	return string(status)
}

func sendVCSPullRequestComment(ctx context.Context, db *gorp.DbMap, vcsClient sdk.VCSAuthorizedClientService, run sdk.EventWorkflowRunPayload, comment string) error {
	pr, err := vcsClient.PullRequest(ctx, run.Contexts.Git.Repository, fmt.Sprintf("%d", run.Contexts.Git.PullRequestID))
	if err != nil {
		log.ErrorWithStackTrace(ctx, err)
		return err
	}

	if pr.Merged || pr.Closed {
		log.Info(ctx, "nothing to do on pr %d", pr, run.Contexts.Git.PullRequestID)
		return nil
	}

	bts, _ := json.Marshal(run.Contexts)
	var runContext map[string]interface{}
	_ = json.Unmarshal(bts, &runContext)

	tmplParams := make(map[string]interface{})
	for k, v := range runContext {
		tmplParams[k] = v
	}
	eventCtx := sdk.EventWorkflowRunPayloadContextEvent{
		Status:   string(run.Status),
		AdminMFA: run.AdminMFA,
	}
	btsEvent, _ := json.Marshal(eventCtx)
	var eventContext map[string]interface{}
	_ = json.Unmarshal(btsEvent, &eventContext)
	tmplParams["event"] = eventContext

	// Templating
	tmpl, err := template.New("workflow_template").Funcs(interpolate.InterpolateHelperFuncs).Delims("[[", "]]").Parse(comment)
	if err != nil {
		log.ErrorWithStackTrace(ctx, err)
		runInfo := sdk.V2WorkflowRunInfo{
			WorkflowRunID: run.ID,
			IssuedAt:      time.Now(),
			Level:         sdk.WorkflowRunInfoLevelError,
			Message:       fmt.Sprintf("unable to parse pullrequest comment: %v", err),
		}

		tx, errT := db.Begin()
		if errT != nil {
			log.ErrorWithStackTrace(ctx, errT)
			// Return original error
			return err
		}
		if errT := workflow_v2.InsertRunInfo(ctx, tx, &runInfo); errT != nil {
			log.ErrorWithStackTrace(ctx, errT)
			// Return original error
			return err
		}
		if errT := tx.Commit(); errT != nil {
			log.ErrorWithStackTrace(ctx, errT)
			// Return original error
			return err
		}
		return err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, tmplParams); err != nil {
		log.ErrorWithStackTrace(ctx, err)
		runInfo := sdk.V2WorkflowRunInfo{
			WorkflowRunID: run.ID,
			IssuedAt:      time.Now(),
			Level:         sdk.WorkflowRunInfoLevelError,
			Message:       fmt.Sprintf("unable to execute template on pullrequest comment: %v", err),
		}

		tx, errT := db.Begin()
		if errT != nil {
			log.ErrorWithStackTrace(ctx, errT)
			// Return original error
			return err
		}
		if errT := workflow_v2.InsertRunInfo(ctx, tx, &runInfo); errT != nil {
			log.ErrorWithStackTrace(ctx, errT)
			// Return original error
			return err
		}
		if errT := tx.Commit(); errT != nil {
			log.ErrorWithStackTrace(ctx, errT)
			// Return original error
			return err
		}
		return err
	}

	prComment := sdk.VCSPullRequestCommentRequest{
		Revision: run.Contexts.Git.Ref,
		Message:  buf.String(),
		ID:       int(run.Contexts.Git.PullRequestID),
	}

	log.Info(ctx, "send comment (revision: %v pr: %v) on repo %s", prComment.Revision, prComment.ID, run.Contexts.Git.Repository)
	if err := vcsClient.PullRequestComment(ctx, run.Contexts.Git.Repository, prComment); err != nil {
		return err
	}

	return nil
}

func pushNotifications(ctx context.Context, db *gorp.DbMap, event sdk.FullEventV2) error {
	if event.ProjectKey == "" || isProgressOnly(event) {
		return nil
	}
	notifications, err := notification_v2.LoadAll(ctx, db, event.ProjectKey, gorpmapper.GetAllOptions.WithDecryption)
	if err != nil {
		return sdk.WrapError(err, "unable to load project %s notifications", event.ProjectKey)
	}
	for _, n := range notifications {
		var canSend bool
		if len(n.Filters) == 0 {
			canSend = true
		} else {
		filterLoop:
			for _, f := range n.Filters {
				for _, evt := range f.Events {
					reg, err := regexp.Compile(evt)
					if err != nil {
						log.ErrorWithStackTrace(ctx, err)
						continue
					}
					if reg.MatchString(string(event.Type)) {
						canSend = true
						break filterLoop
					}
				}
			}
		}
		if !canSend {
			continue
		}

		bts, _ := json.Marshal(event)
		req, err := http.NewRequest("POST", n.WebHookURL, bytes.NewBuffer(bts))
		if err != nil {
			log.Error(ctx, "unable to create request for notification %s for project %s: %v", n.Name, n.ProjectKey, err)
			continue
		}
		for k, v := range n.Auth.Headers {
			req.Header.Set(k, v)
		}

		resp, err := httpClient.Do(req)
		if err != nil {
			log.Error(ctx, "unable to send notification %s for project %s: %v", n.Name, n.ProjectKey, err)
			continue
		}
		if resp.StatusCode >= 400 {
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				log.Error(ctx, "unable to read body %s: %v", string(body), err)
			}
			log.Error(ctx, "unable to send notification %s for project %s. Http code: %d Body: %s", n.Name, n.ProjectKey, resp.StatusCode, string(body))
			_ = resp.Body.Close()
			continue
		}
		log.Debug(ctx, "notification %s - %s send on event %s", n.ProjectKey, n.Name, event.Type)

	}
	return nil
}

// A progress event says nothing new about the state of a run, it only tells a view watching it that
// something moved. It is worth a websocket frame, not an audit trail nor a notification.
func isProgressOnly(e sdk.FullEventV2) bool {
	return e.Type == sdk.EventRunJobStepUpdated
}

func pushToElasticSearch(ctx context.Context, db *gorp.DbMap, e sdk.FullEventV2) error {
	if isProgressOnly(e) {
		return nil
	}

	esServices, err := services.LoadAllByType(ctx, db, sdk.TypeElasticsearch)
	if err != nil {
		return sdk.WrapError(err, "unable to load elasticsearch service")
	}

	if len(esServices) == 0 {
		return nil
	}

	e.Payload = nil
	log.Info(ctx, "sending event %q to %s services", e.Type, sdk.TypeElasticsearch)
	_, code, err := services.NewClient(esServices).DoJSONRequest(context.Background(), "POST", "/v2/events", e, nil)
	if code >= 400 || err != nil {
		return sdk.WrapError(err, "unable to send event %s to elasticsearch [%d]: %v", e.Type, code, err)
	}
	return nil
}
