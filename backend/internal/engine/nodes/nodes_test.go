package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flowpilot/flowpilot/backend/internal/engine"
	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
)

func testScope() map[string]any {
	return map[string]any{
		"start": map[string]any{
			"id":     "123",
			"tok":    "tok-abc",
			"q":      "hello",
			"n":      float64(7),
			"nilval": nil,
			"obj":    map[string]any{"a": float64(1)},
		},
		"run": map[string]any{"id": int64(42), "mode": "debug", "triggerSource": "web_debug"},
	}
}

func TestStartExecutor(t *testing.T) {
	t.Parallel()
	ex := NewStart()
	if ex.Type() != definition.NodeTypeStart || ex.DefaultTimeout().Seconds() != 5 {
		t.Errorf("start metadata: type=%s timeout=%v", ex.Type(), ex.DefaultTimeout())
	}
	res, err := ex.Execute(context.Background(), engine.NodeRequest{
		Inputs:   map[string]any{"q": "hello", "n": float64(1)},
		RawInput: map[string]any{"q": "hello"},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if res.Input["q"] != "hello" || len(res.Input) != 1 {
		t.Errorf("Input = %v, want raw input", res.Input)
	}
	if res.Output["q"] != "hello" || res.Output["n"] != float64(1) {
		t.Errorf("Output = %v, want normalized input", res.Output)
	}
	// Without RawInput the normalized input is recorded as input.
	res, _ = ex.Execute(context.Background(), engine.NodeRequest{Inputs: map[string]any{"q": "x"}})
	if res.Input["q"] != "x" {
		t.Errorf("Input = %v", res.Input)
	}
}

func TestEndExecutor(t *testing.T) {
	t.Parallel()
	ex := NewEnd()
	node := definition.Node{
		ID: "end_1", Type: definition.NodeTypeEnd,
		Config: &definition.EndConfig{Outputs: []definition.EndOutput{
			{Name: "answer", Value: "回答：{{ start.q }}"},
			{Name: "raw", Value: "{{ start.obj }}"},
			{Name: "num", Value: "{{ start.n }}"},
		}},
	}
	res, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node, Scope: testScope()})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if res.Output["answer"] != "回答：hello" {
		t.Errorf("answer = %v", res.Output["answer"])
	}
	if _, ok := res.Output["raw"].(map[string]any); !ok {
		t.Errorf("raw = %#v, want object preserved", res.Output["raw"])
	}
	if res.Output["num"] != float64(7) {
		t.Errorf("num = %#v, want float64(7)", res.Output["num"])
	}
	if res.Input["answer"] != res.Output["answer"] {
		t.Errorf("Input and Output should match for end nodes: %v vs %v", res.Input, res.Output)
	}

	t.Run("resolve error", func(t *testing.T) {
		bad := definition.Node{ID: "end_1", Type: definition.NodeTypeEnd,
			Config: &definition.EndConfig{Outputs: []definition.EndOutput{{Name: "x", Value: "{{ start.missing }}"}}}}
		_, err := ex.Execute(context.Background(), engine.NodeRequest{Node: bad, Scope: testScope()})
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeTemplateResolveError || nodeErr.Retryable {
			t.Fatalf("Execute() error = %v, want non-retryable TEMPLATE_RESOLVE_ERROR", err)
		}
		if !strings.Contains(nodeErr.Message, "end_1") || !strings.Contains(nodeErr.Message, "start.missing") {
			t.Errorf("message = %q, want node ID and failed path", nodeErr.Message)
		}
	})
	t.Run("syntax error", func(t *testing.T) {
		bad := definition.Node{ID: "end_1", Type: definition.NodeTypeEnd,
			Config: &definition.EndConfig{Outputs: []definition.EndOutput{{Name: "x", Value: "{{ broken"}}}}
		_, err := ex.Execute(context.Background(), engine.NodeRequest{Node: bad, Scope: testScope()})
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeTemplateSyntax || nodeErr.Retryable {
			t.Fatalf("Execute() error = %v, want TEMPLATE_SYNTAX", err)
		}
	})
	t.Run("invalid config type", func(t *testing.T) {
		_, err := ex.Execute(context.Background(), engine.NodeRequest{Node: definition.Node{ID: "end_1", Type: definition.NodeTypeEnd}})
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeNodeExecutionFailed {
			t.Fatalf("Execute() error = %v", err)
		}
	})
}

func TestConditionExecutor(t *testing.T) {
	t.Parallel()
	ex := NewCondition()
	expr := `{"type":"group","logic":"and","conditions":[
		{"type":"condition","operator":"eq","left":"{{ start.q }}","right":"hello"},
		{"type":"condition","operator":"gt","left":"{{ start.n }}","right":"3"}
	]}`
	node := definition.Node{ID: "cond_1", Type: definition.NodeTypeCondition,
		Config: &definition.ConditionConfig{Expression: []byte(expr)}}
	res, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node, Scope: testScope()})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if res.Output["result"] != true {
		t.Errorf("result = %v, want true", res.Output["result"])
	}
	exprTree, ok := res.Input["expression"].(map[string]any)
	if !ok {
		t.Fatalf("input.expression = %#v, want object", res.Input["expression"])
	}
	if exprTree["type"] != "group" || exprTree["logic"] != "and" {
		t.Errorf("expression tree = %v", exprTree)
	}
	children, _ := exprTree["conditions"].([]any)
	if len(children) != 2 {
		t.Fatalf("children = %v", exprTree["conditions"])
	}
	first := children[0].(map[string]any)
	if first["left"] != "hello" || first["right"] != "hello" || first["operator"] != "eq" {
		t.Errorf("evaluated leaf = %v", first)
	}
	second := children[1].(map[string]any)
	if second["left"] != float64(7) || second["right"] != "3" {
		t.Errorf("evaluated leaf = %v", second)
	}

	falseExpr := `{"type":"group","logic":"and","conditions":[{"type":"condition","operator":"eq","left":"{{ start.q }}","right":"nope"}]}`
	node.Config = &definition.ConditionConfig{Expression: []byte(falseExpr)}
	res, err = ex.Execute(context.Background(), engine.NodeRequest{Node: node, Scope: testScope()})
	if err != nil || res.Output["result"] != false {
		t.Errorf("false case = %+v, %v", res, err)
	}

	t.Run("template resolve error", func(t *testing.T) {
		badExpr := `{"type":"group","logic":"and","conditions":[{"type":"condition","operator":"is_empty","left":"{{ start.missing }}"}]}`
		node.Config = &definition.ConditionConfig{Expression: []byte(badExpr)}
		_, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node, Scope: testScope()})
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeTemplateResolveError || nodeErr.Retryable {
			t.Fatalf("error = %v, want TEMPLATE_RESOLVE_ERROR", err)
		}
	})

	t.Run("invalid expression", func(t *testing.T) {
		node.Config = &definition.ConditionConfig{Expression: []byte(`{"type":"condition"}`)}
		_, err := ex.Execute(context.Background(), engine.NodeRequest{Node: node, Scope: testScope()})
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeNodeExecutionFailed {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("invalid config type", func(t *testing.T) {
		_, err := ex.Execute(context.Background(), engine.NodeRequest{Node: definition.Node{ID: "c", Type: definition.NodeTypeCondition}})
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeNodeExecutionFailed {
			t.Fatalf("error = %v", err)
		}
	})
}

func httpNode(cfg *definition.HTTPConfig) definition.Node {
	return definition.Node{ID: "http_1", Type: definition.NodeTypeHTTP, Name: "HTTP", Config: cfg}
}

func TestHTTPExecutor_JSONRequestAndResponse(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotQuery, gotToken, gotEmptyHeader, gotContentType string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotToken = r.Header.Get("X-Token")
		gotEmptyHeader = r.Header.Get("X-Empty")
		gotContentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Multi", "first")
		w.Header().Add("X-Multi", "second")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":{"status":"shipped"},"items":[1,2]}`))
	}))
	defer server.Close()

	ex := NewHTTP(true)
	cfg := &definition.HTTPConfig{
		Method:          definition.HTTPMethodPost,
		URL:             server.URL + "/orders/{{ start.id }}",
		Headers:         []definition.HTTPKeyValue{{Key: "X-Token", Value: "{{ start.tok }}"}, {Key: "X-Empty", Value: "{{ start.nilval }}"}},
		Query:           []definition.HTTPKeyValue{{Key: "detail", Value: "true"}, {Key: "skip", Value: "{{ start.nilval }}"}, {Key: "q", Value: "{{ start.q }}"}},
		BodyType:        definition.BodyTypeJSON,
		BodyRaw:         []byte(`{"q":"{{ start.q }}","n":"{{ start.n }}","raw":"n={{ start.n }}","nested":["{{ start.obj }}"]}`),
		FailOnHTTPError: true,
	}
	res, err := ex.Execute(context.Background(), engine.NodeRequest{Node: httpNode(cfg), Scope: testScope()})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if gotMethod != http.MethodPost || gotPath != "/orders/123" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	if gotToken != "tok-abc" || gotEmptyHeader != "" {
		t.Errorf("headers token=%q empty=%q", gotToken, gotEmptyHeader)
	}
	if !strings.HasPrefix(gotContentType, "application/json") {
		t.Errorf("Content-Type = %q", gotContentType)
	}
	for _, part := range []string{"detail=true", "q=hello"} {
		if !strings.Contains(gotQuery, part) {
			t.Errorf("query %q missing %q", gotQuery, part)
		}
	}
	if strings.Contains(gotQuery, "skip=") {
		t.Errorf("query %q should not include nil-valued param", gotQuery)
	}
	if gotBody["q"] != "hello" || gotBody["n"] != float64(7) || gotBody["raw"] != "n=7" {
		t.Errorf("request body = %v", gotBody)
	}
	nested, _ := gotBody["nested"].([]any)
	if len(nested) != 1 {
		t.Fatalf("nested = %v", gotBody["nested"])
	}
	if obj, ok := nested[0].(map[string]any); !ok || obj["a"] != float64(1) {
		t.Errorf("nested[0] = %#v, want object preserved", nested[0])
	}

	if res.Output["statusCode"] != http.StatusOK {
		t.Errorf("statusCode = %v", res.Output["statusCode"])
	}
	if res.Output["truncated"] != false {
		t.Errorf("truncated = %v", res.Output["truncated"])
	}
	headers, _ := res.Output["headers"].(map[string]string)
	if headers["x-multi"] != "first" {
		t.Errorf("headers = %v, want lowercase first value", headers)
	}
	if !strings.Contains(headers["content-type"], "application/json") {
		t.Errorf("content-type header = %q", headers["content-type"])
	}
	body, _ := res.Output["body"].(map[string]any)
	data, _ := body["data"].(map[string]any)
	if data["status"] != "shipped" {
		t.Errorf("response body = %v", res.Output["body"])
	}

	// Recorded input includes resolved fields.
	if res.Input["method"] != "POST" || res.Input["url"] != server.URL+"/orders/123" {
		t.Errorf("input method/url = %v / %v", res.Input["method"], res.Input["url"])
	}
	if _, ok := res.Input["headers"].([]map[string]any); !ok {
		t.Errorf("input headers = %#v", res.Input["headers"])
	}
	queryInput, _ := res.Input["query"].([]map[string]any)
	if len(queryInput) != 3 {
		t.Fatalf("input query = %v", res.Input["query"])
	}
	if v, present := queryInput[1]["value"]; !present || v != nil {
		t.Errorf("nil query value = %v (present=%v), want null", v, present)
	}
	bodyInput, _ := res.Input["body"].(map[string]any)
	if bodyInput["q"] != "hello" {
		t.Errorf("input body = %v", res.Input["body"])
	}
}

func TestHTTPExecutor_TextAndFormBodies(t *testing.T) {
	t.Parallel()
	var gotTextBody, gotTextCT, gotFormBody, gotFormCT string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/text" {
			gotTextBody = string(raw)
			gotTextCT = r.Header.Get("Content-Type")
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("pong"))
			return
		}
		gotFormBody = string(raw)
		gotFormCT = r.Header.Get("Content-Type")
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("form-ok"))
	}))
	defer server.Close()

	ex := NewHTTP(true)

	textRes, err := ex.Execute(context.Background(), engine.NodeRequest{
		Node: httpNode(&definition.HTTPConfig{
			Method: definition.HTTPMethodPost, URL: server.URL + "/text",
			BodyType: definition.BodyTypeText, TextBody: "q={{ start.q }}", FailOnHTTPError: true,
		}), Scope: testScope(),
	})
	if err != nil {
		t.Fatalf("text Execute() error = %v", err)
	}
	if gotTextBody != "q=hello" || !strings.HasPrefix(gotTextCT, "text/plain") {
		t.Errorf("text request body=%q ct=%q", gotTextBody, gotTextCT)
	}
	if textRes.Output["body"] != "pong" {
		t.Errorf("text response body = %v", textRes.Output["body"])
	}

	formRes, err := ex.Execute(context.Background(), engine.NodeRequest{
		Node: httpNode(&definition.HTTPConfig{
			Method: definition.HTTPMethodPost, URL: server.URL + "/form",
			BodyType:        definition.BodyTypeForm,
			Form:            []definition.HTTPKeyValue{{Key: "name", Value: "{{ start.q }}"}, {Key: "skip", Value: "{{ start.nilval }}"}},
			FailOnHTTPError: true,
		}), Scope: testScope(),
	})
	if err != nil {
		t.Fatalf("form Execute() error = %v", err)
	}
	if gotFormBody != "name=hello" {
		t.Errorf("form body = %q, want name=hello", gotFormBody)
	}
	if !strings.HasPrefix(gotFormCT, "application/x-www-form-urlencoded") {
		t.Errorf("form Content-Type = %q", gotFormCT)
	}
	if formRes.Output["body"] != "form-ok" {
		t.Errorf("form response body = %v", formRes.Output["body"])
	}
}

func TestHTTPExecutor_StatusHandling(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/404":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("missing"))
		case "/500":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
		case "/429":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("slow down"))
		case "/302":
			http.Redirect(w, r, "/final", http.StatusFound)
		case "/final":
			_, _ = w.Write([]byte("arrived"))
		}
	}))
	defer server.Close()
	ex := NewHTTP(true)

	t.Run("404 with failOnHttpError true", func(t *testing.T) {
		_, err := ex.Execute(context.Background(), engine.NodeRequest{
			Node:  httpNode(&definition.HTTPConfig{Method: "GET", URL: server.URL + "/404", BodyType: definition.BodyTypeNone, FailOnHTTPError: true}),
			Scope: testScope(),
		})
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeHTTPRequestFailed || nodeErr.Retryable {
			t.Fatalf("error = %v, want non-retryable HTTP_REQUEST_FAILED", err)
		}
		if !strings.Contains(nodeErr.Message, "404") {
			t.Errorf("message = %q", nodeErr.Message)
		}
	})

	t.Run("404 with failOnHttpError false", func(t *testing.T) {
		res, err := ex.Execute(context.Background(), engine.NodeRequest{
			Node:  httpNode(&definition.HTTPConfig{Method: "GET", URL: server.URL + "/404", BodyType: definition.BodyTypeNone, FailOnHTTPError: false}),
			Scope: testScope(),
		})
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if res.Output["statusCode"] != http.StatusNotFound || res.Output["body"] != "missing" {
			t.Errorf("output = %v", res.Output)
		}
	})

	t.Run("500 retryable", func(t *testing.T) {
		_, err := ex.Execute(context.Background(), engine.NodeRequest{
			Node:  httpNode(&definition.HTTPConfig{Method: "GET", URL: server.URL + "/500", BodyType: definition.BodyTypeNone, FailOnHTTPError: true}),
			Scope: testScope(),
		})
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeHTTPRequestFailed || !nodeErr.Retryable {
			t.Fatalf("error = %v, want retryable HTTP_REQUEST_FAILED", err)
		}
	})

	t.Run("429 retryable", func(t *testing.T) {
		_, err := ex.Execute(context.Background(), engine.NodeRequest{
			Node:  httpNode(&definition.HTTPConfig{Method: "GET", URL: server.URL + "/429", BodyType: definition.BodyTypeNone, FailOnHTTPError: true}),
			Scope: testScope(),
		})
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeHTTPRequestFailed || !nodeErr.Retryable {
			t.Fatalf("error = %v, want retryable HTTP_REQUEST_FAILED", err)
		}
	})

	t.Run("redirect followed", func(t *testing.T) {
		res, err := ex.Execute(context.Background(), engine.NodeRequest{
			Node:  httpNode(&definition.HTTPConfig{Method: "GET", URL: server.URL + "/302", BodyType: definition.BodyTypeNone, FailOnHTTPError: true}),
			Scope: testScope(),
		})
		if err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		if res.Output["body"] != "arrived" {
			t.Errorf("body = %v", res.Output["body"])
		}
	})
}

func TestHTTPExecutor_TruncatesLargeResponse(t *testing.T) {
	t.Parallel()
	payload := strings.Repeat("a", httpMaxResponseBytes+100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
	defer server.Close()

	ex := NewHTTP(true)
	res, err := ex.Execute(context.Background(), engine.NodeRequest{
		Node:  httpNode(&definition.HTTPConfig{Method: "GET", URL: server.URL, BodyType: definition.BodyTypeNone, FailOnHTTPError: true}),
		Scope: testScope(),
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if res.Output["truncated"] != true {
		t.Errorf("truncated = %v, want true", res.Output["truncated"])
	}
	body, ok := res.Output["body"].(string)
	if !ok {
		t.Fatalf("body type = %T, want string when truncated", res.Output["body"])
	}
	if len(body) != httpMaxResponseBytes {
		t.Errorf("body length = %d, want %d", len(body), httpMaxResponseBytes)
	}
}

func TestHTTPExecutor_SSRFBlocked(t *testing.T) {
	t.Parallel()
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("should not reach"))
	}))
	defer server.Close()

	ex := NewHTTP(false) // default: private addresses blocked
	_, err := ex.Execute(context.Background(), engine.NodeRequest{
		Node:  httpNode(&definition.HTTPConfig{Method: "GET", URL: server.URL, BodyType: definition.BodyTypeNone, FailOnHTTPError: true}),
		Scope: testScope(),
	})
	var nodeErr *engine.NodeError
	if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeSSRFBlocked || nodeErr.Retryable {
		t.Fatalf("error = %v, want non-retryable SSRF_BLOCKED", err)
	}
	if hits.Load() != 0 {
		t.Errorf("local server was reached %d times despite SSRF blocking", hits.Load())
	}

	for _, blockedURL := range []string{
		"http://127.0.0.1:1/", "http://10.0.0.1/", "http://169.254.169.254/latest/meta-data",
		"http://[::1]:8080/", "ftp://example.com/",
	} {
		_, err := NewHTTP(false).Execute(context.Background(), engine.NodeRequest{
			Node:  httpNode(&definition.HTTPConfig{Method: "GET", URL: blockedURL, BodyType: definition.BodyTypeNone, FailOnHTTPError: true}),
			Scope: testScope(),
		})
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeSSRFBlocked {
			t.Errorf("URL %s: error = %v, want SSRF_BLOCKED", blockedURL, err)
		}
	}
}

func TestHTTPExecutor_NetworkErrorRetryable(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	ex := NewHTTP(true)
	_, err = ex.Execute(context.Background(), engine.NodeRequest{
		Node:  httpNode(&definition.HTTPConfig{Method: "GET", URL: "http://" + addr + "/", BodyType: definition.BodyTypeNone, FailOnHTTPError: true}),
		Scope: testScope(),
	})
	var nodeErr *engine.NodeError
	if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeHTTPRequestFailed || !nodeErr.Retryable {
		t.Fatalf("error = %v, want retryable HTTP_REQUEST_FAILED", err)
	}
}

func TestHTTPExecutor_InputValidationErrors(t *testing.T) {
	t.Parallel()
	ex := NewHTTP(true)
	tests := []struct {
		name     string
		cfg      *definition.HTTPConfig
		scope    map[string]any
		wantCode string
	}{
		{
			name:     "empty evaluated url",
			cfg:      &definition.HTTPConfig{Method: "GET", URL: "{{ start.nilval }}", BodyType: definition.BodyTypeNone, FailOnHTTPError: true},
			scope:    testScope(),
			wantCode: engine.CodeHTTPRequestFailed,
		},
		{
			name:     "template resolve error in body",
			cfg:      &definition.HTTPConfig{Method: "POST", URL: "https://example.com", BodyType: definition.BodyTypeJSON, BodyRaw: []byte(`{"x":"{{ start.missing }}"}`), FailOnHTTPError: true},
			scope:    testScope(),
			wantCode: engine.CodeTemplateResolveError,
		},
		{
			name:     "template syntax error in url",
			cfg:      &definition.HTTPConfig{Method: "GET", URL: "https://example.com/{{ bad", BodyType: definition.BodyTypeNone, FailOnHTTPError: true},
			scope:    testScope(),
			wantCode: engine.CodeTemplateSyntax,
		},
		{
			name:     "newline in header value",
			cfg:      &definition.HTTPConfig{Method: "GET", URL: "https://example.com", Headers: []definition.HTTPKeyValue{{Key: "X-A", Value: "a\nb"}}, BodyType: definition.BodyTypeNone, FailOnHTTPError: true},
			scope:    testScope(),
			wantCode: engine.CodeHTTPRequestFailed,
		},
		{
			name:     "invalid url parse",
			cfg:      &definition.HTTPConfig{Method: "GET", URL: "http://exa mple.com/", BodyType: definition.BodyTypeNone, FailOnHTTPError: true},
			scope:    testScope(),
			wantCode: engine.CodeHTTPRequestFailed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := ex.Execute(context.Background(), engine.NodeRequest{Node: httpNode(tt.cfg), Scope: tt.scope})
			var nodeErr *engine.NodeError
			if !errors.As(err, &nodeErr) || nodeErr.Code != tt.wantCode {
				t.Fatalf("error = %v, want code %s", err, tt.wantCode)
			}
		})
	}

	t.Run("invalid config type", func(t *testing.T) {
		_, err := ex.Execute(context.Background(), engine.NodeRequest{Node: definition.Node{ID: "http_1", Type: definition.NodeTypeHTTP}})
		var nodeErr *engine.NodeError
		if !errors.As(err, &nodeErr) || nodeErr.Code != engine.CodeNodeExecutionFailed {
			t.Fatalf("error = %v", err)
		}
	})
}
