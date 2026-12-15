package routes

import (
	"io"
	"net/http"
	"omnillm/internal/database"
	"omnillm/internal/providers/copilot"
	"omnillm/internal/registry"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCopilotAccountRecovery(t *testing.T) {
	resetAdminTestState(t)
	t.Cleanup(func() { resetAdminTestState(t) })
	var mismatch, reject atomic.Bool
	stubDefaultTransport(t, func(req *http.Request) (*http.Response, error) {
		status, body := 200, ""
		switch req.URL.Path {
		case "/login/device/code":
			body = `{"device_code":"device","user_code":"code","verification_uri":"https://github.com/login/device","expires_in":60,"interval":1}`
		case "/login/oauth/access_token":
			body = `{"access_token":"replacement"}`
		case "/user":
			body = `{"login":"alice","id":11}`
			if mismatch.Load() {
				body = `{"login":"bob","id":12}`
			} else if !strings.Contains(req.Header.Get("Authorization"), "replacement") {
				body = `{"login":"legacy"}`
			}
		case "/copilot_internal/v2/token":
			body = `{"token":"working","expires_at":4102444800}`
			if reject.Load() {
				status, body = 401, "private-upstream-detail"
			}
		case "/models":
			status, body = 503, "temporary"
		default:
			status = 404
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})
	router := newAdminTestRouter()
	call := func(method, path, body string, code int) map[string]any {
		t.Helper()
		r := performJSONRequest(t, router, method, "/api/admin/providers/"+path, body)
		if r.Code != code || strings.Contains(r.Body.String(), "private-upstream-detail") {
			t.Fatalf("%s %s: %d %s", method, path, r.Code, r.Body.String())
		}
		return decodeJSONBody[map[string]any](t, r)
	}
	create := func(token string) string {
		return call("POST", "login", `{"type":"github-copilot","token":"`+token+`"}`, 200)["provider_id"].(string)
	}
	a, b := create("first"), create("second")
	snapshot := func(id string) string {
		r, err := database.NewTokenStore().Get(id)
		if err != nil || r == nil {
			t.Fatal("missing credentials")
		}
		return r.TokenData
	}
	before, other := snapshot(a), snapshot(b)
	original, _ := database.NewProviderInstanceStore().Get(a)
	start := func(id string, code int) map[string]any {
		return call("POST", "login", `{"provider":"`+id+`","method":"oauth"}`, code)
	}
	attempt := func() string { return "login/" + start(a, 202)["flow_id"].(string) }
	wait := func(path, want string) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			r := call("GET", path, "", 200)
			if r["status"] == want && r["provider_id"] == a && r["is_new"] == false {
				return
			}
			if r["status"] != "pending" {
				t.Fatalf("unexpected state %v", r)
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("poll timeout")
	}
	path := attempt()
	start(b, 409)
	call("DELETE", path, "", 200)
	if snapshot(a) != before {
		t.Fatal("cancel changed credentials")
	}
	path = attempt()
	wait(path, "confirm")
	if snapshot(a) != before {
		t.Fatal("published before confirmation")
	}
	activeAuthFlowMu.Lock()
	currentRecovery.deadline = time.Now().Add(-time.Minute)
	activeAuthFlowMu.Unlock()
	if call("POST", path+"/confirm", "{}", 200)["status"] != "expired" || snapshot(a) != before {
		t.Fatal("expired login committed")
	}
	path = attempt()
	wait(path, "confirm")
	call("POST", path+"/confirm", "{}", 200)
	saved := snapshot(a)
	if !strings.Contains(saved, "replacement") || snapshot(b) != other {
		t.Fatal("wrong account changed")
	}
	restored := copilot.NewGitHubCopilotProvider(a, "")
	if err := restored.LoadFromDB(); err != nil || restored.GetToken() != "working" {
		t.Fatal("reload failed")
	}
	after, _ := database.NewProviderInstanceStore().Get(a)
	if after.Name != original.Name || after.Subtitle != original.Subtitle {
		t.Fatal("metadata changed")
	}
	mismatch.Store(true)
	wait(attempt(), "error")
	if snapshot(a) != saved {
		t.Fatal("accepted wrong identity")
	}
	cache := database.NewProviderModelsCacheStore()
	if err := cache.Save(a, "github-copilot", `[{"id":"last-good","enabled":true}]`); err != nil {
		t.Fatal(err)
	}
	call("POST", a+"/models/refresh", "", 500)
	cached, err := cache.Get(a, "github-copilot", database.DefaultCacheTTL)
	if err != nil || cached == nil || !strings.Contains(cached.ModelsData, "last-good") {
		t.Fatal("lost catalog")
	}
	reject.Store(true)
	provider, _ := registry.GetProviderRegistry().GetProvider(a)
	if provider.(*copilot.GitHubCopilotProvider).RefreshToken() == nil {
		t.Fatal("expected rejection")
	}
	if call("POST", a+"/models/refresh", "", 500)["reauth_required"] != true {
		t.Fatal("missing sign-in guidance")
	}
	listed := performJSONRequest(t, router, "GET", "/api/admin/providers", "")
	if strings.Count(listed.Body.String(), `"reauth_required":true`) != 1 {
		t.Fatal("expected one account requiring sign-in")
	}
}
