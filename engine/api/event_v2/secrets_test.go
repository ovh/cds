package event_v2

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/engine/api/bootstrap"
	"github.com/ovh/cds/engine/api/test"
	"github.com/ovh/cds/engine/cache"
	"github.com/ovh/cds/sdk"
)

// publishedEvents returns the events published by publish, after dropping what earlier tests left in
// the queue.
func publishedEvents(store cache.Store, publish func()) []string {
	for {
		ctx, cancel := context.WithTimeout(context.TODO(), 200*time.Millisecond)
		var leftover json.RawMessage
		err := store.DequeueWithContext(ctx, eventQueue, 10*time.Millisecond, &leftover)
		cancel()
		if err != nil || leftover == nil {
			break
		}
	}

	publish()

	var events []string
	for {
		ctx, cancel := context.WithTimeout(context.TODO(), 500*time.Millisecond)
		var e json.RawMessage
		err := store.DequeueWithContext(ctx, eventQueue, 10*time.Millisecond, &e)
		cancel()
		if err != nil || e == nil {
			return events
		}
		events = append(events, string(e))
	}
}

// Events reach websockets and project notifications: a secret handed to a publisher, decrypted or
// taken from a request, must not be in what it publishes.
func TestPublishedEventsCarryNoSecret(t *testing.T) {
	_, store := test.SetupPG(t, bootstrap.InitiliazeDB)
	ctx := context.TODO()
	u := sdk.AuthentifiedUser{Username: "user-1"}
	const secret = "not-for-events"

	events := publishedEvents(store, func() {
		PublishProjectIntegrationEvent(ctx, store, sdk.EventIntegrationUpdated, "PROJ", sdk.ProjectIntegration{
			Name:   "registry",
			Config: sdk.IntegrationConfig{"token": {Type: sdk.IntegrationConfigTypePassword, Value: secret}},
		}, u)
		PublishProjectEvent(ctx, store, sdk.EventProjectCreated, sdk.Project{
			Key:        "PROJ",
			Variables:  []sdk.ProjectVariable{{Name: "password", Type: sdk.SecretVariable, Value: secret}},
			Keys:       []sdk.ProjectKey{{Name: "proj-ssh-proj", Private: secret}},
			VCSServers: []sdk.VCSProject{{Name: "github", Auth: sdk.VCSAuthProject{Token: secret}}},
		}, u)
		PublishProjectVariableSetEvent(ctx, store, sdk.EventVariableSetCreated, "PROJ", sdk.ProjectVariableSet{
			Name:  "set",
			Items: []sdk.ProjectVariableSetItem{{Name: "password", Type: sdk.ProjectVariableTypeSecret, Value: secret}},
		}, u)
		PublishProjectVariableSetItemEvent(ctx, store, sdk.EventVariableSetItemUpdated, "PROJ", "set",
			sdk.ProjectVariableSetItem{Name: "password", Type: sdk.ProjectVariableTypeSecret, Value: secret}, u)
		PublishVCSEvent(ctx, store, sdk.EventVCSUpdated, "PROJ", sdk.VCSProject{Name: "github", Auth: sdk.VCSAuthProject{Token: secret}}, u)
		PublishProjectNotificationEvent(ctx, store, sdk.EventNotificationUpdated, "PROJ", sdk.ProjectNotification{
			Name: "hook",
			Auth: sdk.ProjectNotificationAuth{Headers: map[string]string{"Authorization": secret}},
		}, u)
	})

	require.Len(t, events, 6)
	for _, e := range events {
		// The payload is base64 in the queue: decode the event to read it.
		var full sdk.FullEventV2
		require.NoError(t, json.Unmarshal([]byte(e), &full))
		require.False(t, strings.Contains(string(full.Payload), secret), "%s carries a secret: %s", full.Type, full.Payload)
		require.Contains(t, string(full.Payload), sdk.PasswordPlaceholder, "%s should show where the secret was", full.Type)
	}
}
