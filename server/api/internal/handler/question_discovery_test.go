package handler

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

func TestQuestionDiscoveryUsesOwnedStageAndLoadsAnswersOnDemand(t *testing.T) {
	const questionURL = "https://www.zhihu.com/question/123?utm_source=fixture#notes"
	const answerURL = "https://www.zhihu.com/question/123/answer/456?utm_source=fixture"
	var requests []string
	client := &provider.Client{
		ZhihuBaseURL: "https://zhihu.example.org", ZhihuSecret: "test-secret",
		HTTPClient: &http.Client{Transport: upstreamFixture(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer test-secret" || r.Header.Get("X-Request-Timestamp") == "" {
				t.Fatalf("unexpected Zhihu request: %s %s", r.Method, r.URL)
			}
			if _, ok := r.Context().Deadline(); !ok {
				t.Fatal("question discovery request missing deadline")
			}
			query := r.URL.Query()
			switch r.URL.Path {
			case "/api/v1/user/question_recommendations":
				requests = append(requests, "recommendations")
				if topic := query.Get("Query"); topic != "无缓冲 Channel 学习 Go 并发" || query.Get("Count") != "5" {
					t.Fatalf("wrong recommendation query: %s", query.Encode())
				}
				fmt.Fprintf(w, `{"Code":0,"Data":{"Items":[
					{"Title":"<em>Channel</em> &amp; Goroutine","Url":%q},
					{"Title":"重复问题","Url":"https://www.zhihu.com/question/123"},
					{"Title":"站外无关链接","Url":"https://example.org/question/124"},
					{"Title":"回答页","Url":"https://www.zhihu.com/question/123/answer/456"},
					{"Title":"如何关闭通道","Url":"https://www.zhihu.com/question/124"},
					{"Title":"超过请求数量","Url":"https://www.zhihu.com/question/125"}
				]}}`, questionURL)
			case "/api/v1/content/question_answers":
				offset := query.Get("Offset")
				requests = append(requests, "answers:"+offset)
				if query.Get("QuestionUrl") != "https://www.zhihu.com/question/123" || query.Get("Limit") != "5" {
					t.Fatalf("wrong answers query: %s", query.Encode())
				}
				switch offset {
				case "0":
					fmt.Fprintf(w, `{"Code":0,"Data":{"Items":[
						{"Url":%q,"Summary":"<strong>发送</strong>等待接收 &amp; 同步"},
						{"Url":"https://www.zhihu.com/question/123/answer/456","Summary":"重复回答"},
						{"Url":"https://www.zhihu.com/question/124/answer/999","Summary":"其他问题下的回答"},
						{"Url":"https://www.zhihu.com/question/123/answer/998","Summary":"<p> </p>"},
						{"Url":"https://www.zhihu.com:8443/question/123/answer/997","Summary":"带端口的链接"}
					],"Paging":{"IsEnd":false,"NextOffset":23}}}`, answerURL)
				case "23":
					fmt.Fprint(w, `{"Code":0,"Data":{"Items":[],"Paging":{"IsEnd":false,"NextOffset":37}}}`)
				case "37":
					fmt.Fprint(w, `{"Code":0,"Data":{"Items":[{"Url":"https://www.zhihu.com/question/123/answer/457","Summary":"另一个解法"}],"Paging":{"IsEnd":true}}}`)
				default:
					t.Fatalf("unexpected offset: %s", offset)
				}
			default:
				t.Fatalf("unexpected upstream route: %s", r.URL.Path)
			}
		})},
	}
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "discovery.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	router := NewRouter(db, client)
	ownerSession := callLearning(t, router, "POST", "/session", nil, "", "", 200)
	owner := ownerSession.Result().Cookies()[0]
	ownerID := payload[map[string]string](t, ownerSession)["user_id"]
	otherSession := callLearning(t, router, "POST", "/session", nil, "", "", 200)
	other := otherSession.Result().Cookies()[0]
	otherID := payload[map[string]string](t, otherSession)["user_id"]
	goal, err := repository.CreateGoal(t.Context(), db, ownerID, "go", "学习 Go 并发", []repository.Step{{Title: "无缓冲 Channel"}})
	if err != nil {
		t.Fatal(err)
	}
	otherGoal, err := repository.CreateGoal(t.Context(), db, otherID, "other", "学习摄影", []repository.Step{{Title: "快门"}})
	if err != nil {
		t.Fatal(err)
	}
	// A retired stage remains a valid topic for the owner viewing an older path.
	_, err = db.ExecContext(t.Context(), `INSERT INTO path_versions(goal_id,version,reason,feedback) VALUES (?,2,'新版','');
		UPDATE learning_goals SET path_version=2 WHERE id=?;
		INSERT INTO learning_steps(id,goal_id,position,title,description) VALUES ('new-step',?,1,'有缓冲 Channel','练习有缓冲通道')`, goal.ID, goal.ID, goal.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := "/goals/" + goal.ID + "/zhihu-questions"
	stepQuery := "?step_id=" + goal.Steps[0].ID
	answerPath := path + "/123/answers" + stepQuery
	callLearning(t, router, "GET", "/home", owner, "", "", 200)
	callLearning(t, router, "GET", path+stepQuery, nil, "", "", 401)
	callLearning(t, router, "GET", path+stepQuery, other, "", "", 404)
	callLearning(t, router, "GET", answerPath, other, "", "", 404)
	callLearning(t, router, "GET", path+"?step_id="+otherGoal.Steps[0].ID, owner, "", "", 404)
	callLearning(t, router, "GET", path, owner, "", "", 400)
	callLearning(t, router, "GET", path+"/abc/answers"+stepQuery, owner, "", "", 400)
	for _, badOffset := range []string{"", "-1", "9007199254740992", "a", "2&offset=3"} {
		callLearning(t, router, "GET", answerPath+"&offset="+badOffset, owner, "", "", 400)
	}
	if len(requests) != 0 {
		t.Fatalf("unexpected upstream requests before discovery: %v", requests)
	}

	questions := payload[struct{ Questions []provider.ZhihuQuestion }](t, callLearning(t, router, "GET", path+stepQuery+"&query=other", owner, "", "", 200)).Questions
	if len(questions) != 2 || questions[0] != (provider.ZhihuQuestion{ID: "123", Title: "Channel & Goroutine", URL: questionURL}) || questions[1].ID != "124" {
		t.Fatalf("wrong related questions: %+v", questions)
	}
	if !slices.Equal(requests, []string{"recommendations"}) {
		t.Fatalf("answers were fetched before request: %v", requests)
	}

	page := payload[provider.ZhihuAnswerPage](t, callLearning(t, router, "GET", answerPath, owner, "", "", 200))
	if page.NextOffset == nil || *page.NextOffset != 23 || len(page.Answers) != 1 || page.Answers[0] != (provider.ZhihuAnswer{ID: "456", Excerpt: "发送等待接收 & 同步", URL: answerURL}) {
		t.Fatalf("wrong answer page: %+v", page)
	}
	page = payload[provider.ZhihuAnswerPage](t, callLearning(t, router, "GET", answerPath+"&offset=23", owner, "", "", 200))
	if page.Answers == nil || len(page.Answers) != 0 || page.NextOffset == nil || *page.NextOffset != 37 {
		t.Fatalf("empty page lost next offset: %+v", page)
	}
	last := callLearning(t, router, "GET", answerPath+"&offset=37", owner, "", "", 200)
	page = payload[provider.ZhihuAnswerPage](t, last)
	if page.NextOffset != nil || len(page.Answers) != 1 || page.Answers[0].ID != "457" || !strings.Contains(last.Body.String(), `"next_offset":null`) {
		t.Fatalf("wrong final answer page: %s", last.Body.String())
	}
	if !slices.Equal(requests, []string{"recommendations", "answers:0", "answers:23", "answers:37"}) {
		t.Fatalf("unexpected requests: %v", requests)
	}
}

func TestQuestionDiscoveryDistinguishesUpstreamFailuresFromEmptyResults(t *testing.T) {
	var responseBody string
	client := &provider.Client{
		ZhihuBaseURL: "https://zhihu.example.org", ZhihuSecret: "test-secret",
		HTTPClient: &http.Client{Transport: upstreamFixture(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, responseBody)
		})},
	}
	db, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "discovery.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	router := NewRouter(db, client)
	session := callLearning(t, router, "POST", "/session", nil, "", "", 200)
	owner := session.Result().Cookies()[0]
	ownerID := payload[map[string]string](t, session)["user_id"]
	goal, err := repository.CreateGoal(t.Context(), db, ownerID, "go", "学习 Go 并发", []repository.Step{{Title: "Channel"}})
	if err != nil {
		t.Fatal(err)
	}
	path := "/goals/" + goal.ID + "/zhihu-questions"
	stepQuery := "?step_id=" + goal.Steps[0].ID
	responseBody = `{"Code":0,"Data":{"Items":[]}}`
	if got := callLearning(t, router, "GET", path+stepQuery, owner, "", "", 200).Body.String(); got != `{"questions":[]}` {
		t.Fatalf("empty recommendation list: %s", got)
	}
	for _, tc := range []struct{ route, body, code string }{
		{"", `{"Code":30001}`, "zhihu_rate_limited"},
		{"/123/answers", `{"Code":0,"Data":{"Items":[],"Paging":{"IsEnd":false,"NextOffset":1}}}`, "zhihu_invalid_response"},
		{"/123/answers", `{"Code":0,"Data":{"Items":[],"Paging":{"IsEnd":false,"NextOffset":9007199254740992}}}`, "zhihu_invalid_response"},
	} {
		responseBody = tc.body
		result := callLearning(t, router, "GET", path+tc.route+stepQuery+"&offset=1", owner, "", "", 503)
		if got := payload[map[string]string](t, result)["code"]; got != tc.code {
			t.Fatalf("expected %s but got %s", tc.code, got)
		}
	}
}
