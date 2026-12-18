package forgejo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/sdk"
)

func TestTag(t *testing.T) {
	const tagJSON = `{"name":"v1.0","message":"release","id":"tagsha","commit":{"sha":"commitsha"}}`
	const tagger = `"tagger":{"name":"John Doe","email":"jdoe@example.com"},"object":{"sha":"commitsha","type":"commit"}`

	tests := []struct {
		name          string
		gitTagStatus  int
		gitTagBody    string
		wantErr       bool
		wantSignature string
		wantVerified  bool
		wantReason    string
	}{
		{
			name:          "signed tag verified by forgejo",
			gitTagStatus:  http.StatusOK,
			gitTagBody:    `{"tag":"v1.0","sha":"tagsha",` + tagger + `,"verification":{"verified":true,"reason":"","signature":"tagsig","payload":"object commitsha\ntype commit\ntag v1.0\n","signer":{"name":"jdoe","email":"jdoe@example.com"}}}`,
			wantSignature: "tagsig",
			wantVerified:  true,
		},
		{
			name:          "signed tag not verified by forgejo",
			gitTagStatus:  http.StatusOK,
			gitTagBody:    `{"tag":"v1.0","sha":"tagsha",` + tagger + `,"verification":{"verified":false,"reason":"gpg.error.no_gpg_keys_found","signature":"tagsig","payload":"object commitsha\ntype commit\ntag v1.0\n"}}`,
			wantSignature: "tagsig",
			wantReason:    "gpg.error.no_gpg_keys_found",
		},
		{
			name:         "unsigned annotated tag on a signed commit",
			gitTagStatus: http.StatusOK,
			gitTagBody:   `{"tag":"v1.0","sha":"tagsha",` + tagger + `,"verification":{"verified":true,"reason":"","signature":"commitsig","payload":"tree treesha\nparent parentsha\n","signer":{"name":"jdoe","email":"jdoe@example.com"}}}`,
		},
		{
			name:         "lightweight tag",
			gitTagStatus: http.StatusBadRequest,
			gitTagBody:   `{"message":"GetAnnotatedTag"}`,
		},
		{
			name:         "forgejo error",
			gitTagStatus: http.StatusInternalServerError,
			gitTagBody:   `internal error`,
			wantErr:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/v1/repos/ovh/cds/tags/v1.0", func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tagJSON))
			})
			mux.HandleFunc("GET /api/v1/repos/ovh/cds/git/tags/tagsha", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.gitTagStatus)
				_, _ = w.Write([]byte(tt.gitTagBody))
			})
			// The tagged commit signature must never be read
			mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("unexpected call to %s", r.URL.Path)
				w.WriteHeader(http.StatusInternalServerError)
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()
			client := &forgejoClient{client: newForgejoHTTPClient(srv.URL, "user", "token")}

			tag, err := client.Tag(context.TODO(), "ovh/cds", "v1.0")
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "v1.0", tag.Tag)
			require.Equal(t, "tagsha", tag.Sha)
			require.Equal(t, "commitsha", tag.Hash)
			require.Equal(t, tt.wantSignature, tag.Signature)
			require.Equal(t, tt.wantVerified, tag.Verified)
			require.Equal(t, tt.wantReason, tag.VerificationReason)
			if tt.gitTagStatus == http.StatusOK {
				require.Equal(t, sdk.VCSAuthor{Name: "John Doe", Email: "jdoe@example.com", DisplayName: "John Doe"}, tag.Tagger)
			}
		})
	}
}
