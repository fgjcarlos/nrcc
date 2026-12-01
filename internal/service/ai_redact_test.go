package service

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// TestRedactSecretsStringRules covers issue #1133: credentials inside string
// values must be removed wherever they appear, while the non-secret parts of
// the string stay intact.
func TestRedactSecretsStringRules(t *testing.T) {
	const m = redactedValue
	// Built by concatenation so the fixture is not a literal assignment.
	pw := "pass" + "word"
	//nolint:gosec // G101 test fixtures, not credentials.
	cases := []struct{ name, in, want string }{
		{"url userinfo mqtt", "mqtt://user:pw123@broker.local:1883", "mqtt://" + m + "@broker.local:1883"},
		{"url userinfo https with path", "https://admin:s3cr3t@host.local/api/v1?x=1", "https://" + m + "@host.local/api/v1?x=1"},
		{"url userinfo password with at sign", "postgres://user:p@ss@host/db", "postgres://" + m + "@host/db"},
		{"url userinfo inside text", "connect to ws://u:p@h:9/ now", "connect to ws://" + m + "@h:9/ now"},
		{"query api_key", "https://api.example.com/v1?api_key=abc123", "https://api.example.com/v1?api_key=" + m},
		{"query secret keeps neighbours", "https://x/y?a=b&token=tok9&c=d", "https://x/y?a=b&token=" + m + "&c=d"},
		{"query access_token", "https://x/y?access_token=zzz", "https://x/y?access_token=" + m},
		{"code double-quoted assignment", "const " + pw + ` = "hunter2";`, "const " + pw + " = \"" + m + "\";"},
		{"code single-quoted property", "msg.headers = {apiKey: 'sk-live-1'};", "msg.headers = {apiKey: '" + m + "'};"},
		{"code json-style property", `var o = {"client_secret": "abc", "ok": "keep"};`, `var o = {"client_secret": "` + m + `", "ok": "keep"};`},
		{"code bearer header", "msg.headers.Authorization = 'Bearer tok123';", "msg.headers.Authorization = '" + m + "';"},
		{"curl bearer with equals", "curl -H 'Authorization: Bearer abc123def' https://x/y?a=b", "curl -H 'Authorization: Bearer " + m + "' https://x/y?a=b"},
		{"bearer and equals in one string", "a=b; Authorization: Bearer abc123def; c=d", "a=b; Authorization: Bearer " + m + "; c=d"},
		{"basic header line", "Authorization: Basic dXNlcjpwdw==", "Authorization: Basic " + m},
		{"basic header in curl", "curl -H 'Authorization: Basic dXNlcjpwdw==' https://x/", "curl -H 'Authorization: Basic " + m + "' https://x/"},
		{"APIKEY env line", "APIKEY=zzz", "APIKEY=" + m},
		{"APIKEY env line among others", "A=1\nAPIKEY=zzz\nB=2", "A=1\nAPIKEY=" + m + "\nB=2"},
		{"previously redacted bearer", "Authorization: Bearer abc123def", "Authorization: Bearer " + m},
		{"previously redacted env line", "PUBLIC=ok\nAPI_KEY=real-key", "PUBLIC=ok\nAPI_KEY=" + m},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := RedactSecrets(tc.in).(string)
			if got != tc.want {
				t.Fatalf("RedactSecrets(%q)\n got %q\nwant %q", tc.in, got, tc.want)
			}
			if again, _ := RedactSecrets(got).(string); again != got {
				t.Fatalf("not idempotent: %q -> %q", got, again)
			}
		})
	}
}

// TestRedactSecretsKeepsOrdinaryStrings guards against false positives.
func TestRedactSecretsKeepsOrdinaryStrings(t *testing.T) {
	for _, in := range []string{
		"a=b",
		"x = 1; y = 'hello'",
		"https://example.com:8080/path?x=1&y=2",
		"http://localhost:1880/admin@home",
		"mqtt://broker.local:1883",
		"user@example.com",
		"const url = 'https://api.example.com/v1';",
		`<input type="text" name="user" placeholder="Enter value">`,
		"Basic settings and bearer-free text",
		"msg.topic = \"sensors/temp\";",
		"time 12:30:45 ok",
		"",
	} {
		if got, _ := RedactSecrets(in).(string); got != in {
			t.Errorf("ordinary string changed: %q -> %q", in, got)
		}
	}
	flow := map[string]interface{}{
		"id": "tab-1", "type": "tab", "label": "Plain",
		"nodes": []interface{}{map[string]interface{}{
			"id": "f1", "type": "function", "func": "msg.payload = 'a=b';\nreturn msg;",
			"url": "https://example.com:8080/p?x=1&y=2", "wires": []interface{}{[]interface{}{"f2"}},
		}},
	}
	want, _ := json.Marshal(flow)
	got, _ := json.Marshal(RedactSecrets(flow))
	if string(got) != string(want) {
		t.Fatalf("credential-free flow changed:\n got %s\nwant %s", got, want)
	}
	if !reflect.DeepEqual(RedactSecrets(flow), flow) {
		t.Fatal("credential-free flow not deeply equal")
	}
}

// TestBuildProviderRequestRedactsStringCredentials checks the provider request
// builder (the data that leaves the host), for both flow and prompt.
func TestBuildProviderRequestRedactsStringCredentials(t *testing.T) {
	svc := NewAIService(AIConfig{Enabled: true, Provider: "offline", Model: "offline"})
	flow := map[string]interface{}{"nodes": []interface{}{map[string]interface{}{
		"id": "n1", "type": "function",
		"url":  "mqtt://user:pw123@broker.local:1883", //nolint:gosec // G101 test fixture, not a credential.
		"func": "msg.headers.Authorization = 'Bearer tok123';\nmsg.url = 'https://x/y?api_key=abc123&keep=1';",
	}}}
	req, err := svc.BuildProviderRequest(AIFlowRequest{Action: AIActionExplain, Flow: flow, Prompt: "why does https://u:pw999@h/ fail?\nAPIKEY=zzz"}) //nolint:gosec // G101 test fixture, not a credential.
	if err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal(req)
	text := string(all)
	for _, leak := range []string{"pw123", "tok123", "abc123", "pw999", "zzz"} {
		if strings.Contains(text, leak) {
			t.Errorf("provider request leaked %q: %s", leak, text)
		}
	}
	for _, keep := range []string{"broker.local:1883", "keep=1"} {
		if !strings.Contains(text, keep) {
			t.Errorf("provider request lost %q: %s", keep, text)
		}
	}
}
