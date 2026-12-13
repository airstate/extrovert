package api_test

import (
	"testing"

	"core/api"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The same cases as spikes/s3-contract/probe.ts: Go and the CLI must agree on pointer and keyword.
func TestValidatorMatchesTheCLI(t *testing.T) {
	v, err := api.NewValidator()
	require.NoError(t, err)

	long := func(c string, n int) string {
		out := ""
		for i := 0; i < n; i++ {
			out += c
		}
		return out
	}
	cases := []struct {
		name, schema, body string
		want               []api.Problem
	}{
		{"room ok", "api/room-create.req.json", `{"maxParticipantCount":3}`, nil},
		{"room bad count", "api/room-create.req.json", `{"maxParticipantCount":99}`, []api.Problem{{"/maxParticipantCount", "maximum"}}},
		{"room short key", "api/room-create.req.json", `{"preferredKey":"abc"}`, []api.Problem{{"/preferredKey", "pattern"}}},
		{"peer bad id", "events/peer-entered.json", `{"peer":{"id":"NOPE","identityKey":"` + long("x", 3499) + `","userName":"a","alias":"b","isOwner":false,"present":true}}`, []api.Problem{{"/peer/id", "pattern"}}},
		{"envelope bad date", "events/envelope.json", `{"seq":1,"at":"yesterday","type":"message","data":{}}`, []api.Problem{{"/at", "format"}}},
		{"message extra field", "events/message.json", `{"bid":"` + long("a", 21) + `","from":"` + long("a", 26) + `","envelope":{"v":1,"from":"` + long("a", 26) + `","to":"` + long("b", 26) + `","epoch":1,"n":1,"nonce":"` + long("n", 32) + `","ct":"c","extra":1}}`, []api.Problem{{"/envelope", "additionalProperties"}}},
		{"message to too many", "api/message-send.req.json", `{"bid":"` + long("a", 21) + `","envelopes":[],"to":[]}`, []api.Problem{{"/envelopes", "minItems"}, {"/to", "minItems"}}},
		{"error envelope", "common/error.json", `{"ok":false,"error":{"code":"slow_down","retryAfterMs":5000}}`, nil},
		{"not json", "api/room-create.req.json", `{`, []api.Problem{{"", "json"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := v.Validate(tc.schema, []byte(tc.body))
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}
