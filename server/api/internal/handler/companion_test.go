package handler

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"kanshan.local/api/internal/repository"
)

type companionFixture struct {
	db           *sql.DB
	router       http.Handler
	ownerID      string
	owner, other *http.Cookie
}

func newCompanionFixture(t *testing.T) *companionFixture {
	t.Helper()
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "companion.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	router := NewRouter(db, nil)
	session := callLearning(t, router, http.MethodPost, "/session", nil, "", "", http.StatusOK)
	other := callLearning(t, router, http.MethodPost, "/session", nil, "", "", http.StatusOK).Result().Cookies()[0]
	return &companionFixture{db: db, router: router, ownerID: payload[map[string]string](t, session)["user_id"], owner: session.Result().Cookies()[0], other: other}
}

func (f *companionFixture) settings(t *testing.T, cookie *http.Cookie) repository.CompanionSettings {
	t.Helper()
	return payload[repository.CompanionSettings](t, callLearning(t, f.router, http.MethodGet, "/companion/settings", cookie, "", "", http.StatusOK))
}

func (f *companionFixture) patch(t *testing.T, body string) repository.CompanionSettings {
	t.Helper()
	return payload[repository.CompanionSettings](t, callLearning(t, f.router, http.MethodPatch, "/companion/settings", f.owner, body, "", http.StatusOK))
}

func (f *companionFixture) claim(t *testing.T, cookie *http.Cookie) repository.GreetingClaim {
	t.Helper()
	response := callLearning(t, f.router, http.MethodPost, "/companion/greeting", cookie, "", "", http.StatusOK)
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("greeting response can be cached across sessions")
	}
	claim := payload[repository.GreetingClaim](t, response)
	if claim.Greeting == nil && !strings.Contains(response.Body.String(), `"greeting":null`) {
		t.Fatal("skipped greeting must be explicitly null")
	}
	return claim
}

func (f *companionFixture) goal(t *testing.T) *repository.Goal {
	t.Helper()
	goal, err := repository.CreateGoal(t.Context(), f.db, f.ownerID, "companion-goal", "理解 Go 并发", []repository.Step{
		{Title: "Channel", Description: "解释发送与接收"},
		{Title: "Select", Description: "解释多个通道的选择"},
		{Title: "实践", Description: "写一个同步例子"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return goal
}

func TestCompanionControlsAndAtomicGreetingThroughRouter(t *testing.T) {
	f := newCompanionFixture(t)
	defaults := repository.CompanionSettings{GreetingsEnabled: true}
	for _, request := range []struct{ method, path, body string }{
		{http.MethodGet, "/companion/settings", ""},
		{http.MethodPatch, "/companion/settings", `{}`},
		{http.MethodPost, "/companion/greeting", `{}`},
	} {
		response := callLearning(t, f.router, request.method, request.path, nil, request.body, "", http.StatusUnauthorized)
		if payload[map[string]string](t, response)["code"] != "unauthorized" || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("companion route bypassed session middleware")
		}
	}
	if settings := f.settings(t, f.owner); settings != defaults {
		t.Fatalf("unexpected initial settings: %+v", settings)
	}
	for _, test := range []struct {
		body string
		want repository.CompanionSettings
	}{
		{`{"greetings_enabled":false}`, repository.CompanionSettings{}},
		{`{"greetings_enabled":true,"do_not_disturb":true}`, repository.CompanionSettings{GreetingsEnabled: true, DoNotDisturb: true}},
		{`{"do_not_disturb":false,"resting":true}`, repository.CompanionSettings{GreetingsEnabled: true, Resting: true}},
	} {
		if settings := f.patch(t, test.body); settings != test.want || f.settings(t, f.owner) != test.want {
			t.Fatalf("partial settings update was lost: %+v", settings)
		}
		if claim := f.claim(t, f.owner); claim.Greeting != nil || claim.Settings != test.want {
			t.Fatalf("disabled, quiet or resting setting did not suppress greeting: %+v", claim)
		}
		if settings := f.settings(t, f.other); settings != defaults {
			t.Fatalf("another identity inherited changed settings: %+v", settings)
		}
	}
	if settings := f.patch(t, `{"resting":false}`); settings != defaults {
		t.Fatalf("resume changed unrelated settings: %+v", settings)
	}
	goal := f.goal(t)
	completionPath := "/goals/" + goal.ID + "/steps/" + goal.Steps[0].ID + "/completion"
	callLearning(t, f.router, http.MethodPut, completionPath, f.owner, "", "", http.StatusOK)
	before := payload[repository.Home](t, callLearning(t, f.router, http.MethodGet, "/home", f.owner, "", "", http.StatusOK))
	const attempts = 12
	responses := make(chan *httptest.ResponseRecorder, attempts)
	for range attempts {
		go func() {
			request := httptest.NewRequest(http.MethodPost, "/api/v1/companion/greeting", nil).WithContext(t.Context())
			request.AddCookie(f.owner)
			response := httptest.NewRecorder()
			f.router.ServeHTTP(response, request)
			responses <- response
		}()
	}
	issued := 0
	for range attempts {
		response := <-responses
		if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("concurrent claim failed: %d %s", response.Code, response.Body.String())
		}
		claim := payload[repository.GreetingClaim](t, response)
		if claim.Settings != defaults {
			t.Fatalf("claim lost settings: %+v", claim.Settings)
		}
		if claim.Greeting != nil {
			issued++
			if claim.Greeting.GoalID == nil || *claim.Greeting.GoalID != goal.ID || claim.Greeting.StepID == nil || *claim.Greeting.StepID != goal.Steps[1].ID || !strings.Contains(claim.Greeting.Message, goal.Steps[1].Title) {
				t.Fatalf("greeting did not use current local progress: %+v", claim.Greeting)
			}
		}
	}
	if issued != 1 {
		t.Fatalf("concurrent requests issued %d greetings, want exactly one", issued)
	}
	if claim := f.claim(t, f.owner); claim.Greeting != nil {
		t.Fatal("repeated claim bypassed the rolling 24-hour interval")
	}
	f.patch(t, `{"greetings_enabled":false}`)
	f.patch(t, `{"greetings_enabled":true}`)
	if claim := f.claim(t, f.owner); claim.Greeting != nil {
		t.Fatal("changing settings reset the greeting interval")
	}
	if settings := f.settings(t, f.other); settings != defaults {
		t.Fatalf("settings leaked to another identity: %+v", settings)
	}
	other := f.claim(t, f.other)
	if other.Greeting == nil || other.Greeting.Message == "" || other.Greeting.GoalID != nil || other.Greeting.StepID != nil {
		t.Fatalf("another identity could not receive its own generic greeting: %+v", other)
	}
	after := payload[repository.Home](t, callLearning(t, f.router, http.MethodGet, "/home", f.owner, "", "", http.StatusOK))
	if !reflect.DeepEqual(before, after) {
		t.Fatal("greeting changed progress or XP")
	}
}

func TestCompanionSleepyChatPersistsRestWithoutChangingGreetingSwitch(t *testing.T) {
	f := newCompanionFixture(t)
	goal := f.goal(t)
	f.patch(t, `{"greetings_enabled":false}`)
	path := "/conversations/" + goal.ConversationID + "/messages"
	response := callLearning(t, f.router, http.MethodPost, path, f.owner, `{"content":"我累了，想休息"}`, "rest", http.StatusOK)
	if !strings.Contains(response.Body.String(), "event: done") || !strings.Contains(response.Body.String(), `"companion_state":"sleepy"`) {
		t.Fatalf("rest chat did not complete: %s", response.Body.String())
	}
	if settings := f.settings(t, f.owner); settings != (repository.CompanionSettings{Resting: true}) {
		t.Fatalf("completed sleepy chat did not preserve the switch and persist rest: %+v", settings)
	}
	if settings := f.settings(t, f.other); settings != (repository.CompanionSettings{GreetingsEnabled: true}) {
		t.Fatalf("another identity inherited the sleepy state: %+v", settings)
	}
	if claim := f.claim(t, f.owner); claim.Greeting != nil || !claim.Settings.Resting {
		t.Fatalf("resting learner received a greeting: %+v", claim)
	}
	if settings := f.patch(t, `{"resting":false}`); settings != (repository.CompanionSettings{}) {
		t.Fatalf("resume enabled a disabled greeting switch: %+v", settings)
	}
	if claim := f.claim(t, f.owner); claim.Greeting != nil || claim.Settings.GreetingsEnabled {
		t.Fatal("resuming rest bypassed the disabled greeting switch")
	}
	f.patch(t, `{"greetings_enabled":true}`)
	if claim := f.claim(t, f.owner); claim.Greeting == nil || claim.Settings.Resting {
		t.Fatalf("explicit resume and enable did not restore greeting: %+v", claim)
	}
	if settings := f.settings(t, f.other); settings != (repository.CompanionSettings{GreetingsEnabled: true}) {
		t.Fatalf("sleepy state leaked to another identity: %+v", settings)
	}
}

func TestCompanionRejectsInvalidSettingsAndGreetingInputs(t *testing.T) {
	f := newCompanionFixture(t)
	for _, body := range []string{
		``, `{`, `{}`, `null`, `[]`, `true`, `{"greetings_enabled":null}`, `{"do_not_disturb":null}`, `{"resting":null}`,
		`{"greetings_enabled":0}`, `{"do_not_disturb":"false"}`, `{"resting":{}}`, `{"unknown":true}`,
		`{"greetings_enabled":false,"user_id":true}`, `{"GREETINGS_ENABLED":false}`, `{"resting":false} {}`,
		`{"resting":false} trailing`, `{"` + strings.Repeat("x", 16<<10) + `":true}`,
	} {
		response := callLearning(t, f.router, http.MethodPatch, "/companion/settings", f.owner, body, "", http.StatusBadRequest)
		if payload[map[string]string](t, response)["code"] != "invalid_request" {
			t.Fatal("settings validation did not return the shared error")
		}
	}
	if settings := f.settings(t, f.owner); settings != (repository.CompanionSettings{GreetingsEnabled: true}) {
		t.Fatalf("invalid patch changed settings: %+v", settings)
	}
	for _, body := range []string{`{}`, `null`, `[]`, `true`, `{"user_id":"other"}`, `invalid`, strings.Repeat(" ", (16<<10)+1)} {
		response := callLearning(t, f.router, http.MethodPost, "/companion/greeting", f.owner, body, "", http.StatusBadRequest)
		if payload[map[string]string](t, response)["code"] != "invalid_request" {
			t.Fatal("greeting input validation did not return the shared error")
		}
	}
	response := callLearning(t, f.router, http.MethodPost, "/companion/greeting", f.owner, " \n\t ", "", http.StatusOK)
	claim := payload[repository.GreetingClaim](t, response)
	if claim.Greeting == nil || !strings.Contains(response.Body.String(), `"goal_id":null`) || !strings.Contains(response.Body.String(), `"step_id":null`) {
		t.Fatal("empty request could not receive a generic greeting after invalid attempts")
	}
}
