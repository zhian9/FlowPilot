package definition

import (
	"encoding/json"
	"strings"
	"testing"
)

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func oneNodeDef(t *testing.T, node map[string]any) []byte {
	t.Helper()
	return marshal(t, map[string]any{
		"schemaVersion": 1,
		"nodes":         []any{node},
		"edges":         []any{},
	})
}

func startNode(id string) map[string]any {
	return map[string]any{
		"id":   id,
		"type": "start",
		"config": map[string]any{
			"inputs": []any{map[string]any{"name": "q", "type": "string", "required": true}},
		},
	}
}

func endNode(id string) map[string]any {
	return map[string]any{
		"id":   id,
		"type": "end",
		"config": map[string]any{
			"outputs": []any{map[string]any{"name": "result", "value": "{{ " + id + ".x }}"}},
		},
	}
}

func hasErr(errs []ValidationError, code, pathContains, msgContains string) bool {
	for _, e := range errs {
		if e.Code != code {
			continue
		}
		if pathContains != "" && !strings.Contains(e.Path, pathContains) {
			continue
		}
		if msgContains != "" && !strings.Contains(e.Message, msgContains) {
			continue
		}
		return true
	}
	return false
}

func TestParseDefaultDefinition(t *testing.T) {
	t.Parallel()
	def, errs := Parse(DefaultDefinition())
	if len(errs) != 0 {
		t.Fatalf("Parse(DefaultDefinition()) errors = %+v", errs)
	}
	if def.SchemaVersion != 1 || len(def.Nodes) != 2 || len(def.Edges) != 1 {
		t.Fatalf("parsed definition = %+v", def)
	}
	start, end := def.Nodes[0], def.Nodes[1]
	if start.ID != "start_1" || start.Type != NodeTypeStart || start.Name != "开始" || start.TimeoutMs != 5000 {
		t.Errorf("start node = %+v", start)
	}
	if start.Retry != (Retry{MaxAttempts: 1, BackoffMs: 500}) {
		t.Errorf("start retry = %+v, want {1 500}", start.Retry)
	}
	if !start.ConfigValid {
		t.Error("start ConfigValid = false")
	}
	cfg, ok := start.Config.(*StartConfig)
	if !ok || len(cfg.Inputs) != 1 {
		t.Fatalf("start config = %#v", start.Config)
	}
	in := cfg.Inputs[0]
	if in.Name != "query" || in.Type != InputTypeString || !in.Required || in.Description != "" || in.Default != nil {
		t.Errorf("input = %+v", in)
	}
	inputs := def.StartInputs()
	if len(inputs) != 1 || inputs[0].Name != "query" {
		t.Errorf("StartInputs() = %+v", inputs)
	}
	if end.ID != "end_1" || end.Name != "结束" || !end.ConfigValid {
		t.Errorf("end node = %+v", end)
	}
	edge := def.Edges[0]
	if edge.Source != "start_1" || edge.SourceHandle != "out" || edge.Target != "end_1" || edge.TargetHandle != "in" {
		t.Errorf("edge = %+v", edge)
	}
}

func TestParseDefaultsForAllNodeTypes(t *testing.T) {
	t.Parallel()
	raw := marshal(t, map[string]any{
		"schemaVersion": 1,
		"nodes": []any{
			map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}}},
			map[string]any{"id": "l", "type": "llm", "retry": map[string]any{"maxAttempts": 2}, "position": map[string]any{"x": 12.5, "y": -3},
				"config": map[string]any{"modelConfigId": 1, "userPrompt": "hi"}},
			map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://example.com"}},
			map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"knowledgeBaseId": 2, "query": "{{ s.q }}"}},
			map[string]any{"id": "a", "type": "agent", "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi"}},
			map[string]any{"id": "j", "type": "json_parse", "config": map[string]any{"input": "{{ s.q }}", "path": "a.b[0]"}},
			map[string]any{"id": "approval", "type": "human_approval", "config": map[string]any{"title": "确认 {{ s.q }}"}},
			map[string]any{"id": "code1", "type": "code", "config": map[string]any{"input": "{{ s.q }}", "code": "return input;"}},
			map[string]any{"id": "c", "type": "condition", "config": map[string]any{"expression": map[string]any{
				"type": "group", "logic": "and", "conditions": []any{map[string]any{
					"type": "condition", "left": "{{ s.q }}", "operator": "is_empty",
				}},
			}}},
			map[string]any{"id": "e", "type": "end", "config": map[string]any{"outputs": []any{map[string]any{"name": "r", "value": "{{ s.q }}"}}}},
		},
		"edges": []any{},
	})
	def, errs := Parse(raw)
	if len(errs) != 0 {
		t.Fatalf("Parse() errors = %+v", errs)
	}
	byID := map[string]Node{}
	for _, n := range def.Nodes {
		byID[n.ID] = n
	}

	llm := byID["l"]
	if llm.Name != "大语言模型" || llm.TimeoutMs != 120000 || llm.Position != (Position{X: 12.5, Y: -3}) {
		t.Errorf("llm node = %+v", llm)
	}
	if llm.Retry != (Retry{MaxAttempts: 2, BackoffMs: 500}) {
		t.Errorf("llm retry = %+v, want {2 500}", llm.Retry)
	}
	lcfg := llm.Config.(*LLMConfig)
	if lcfg.Temperature != 0.7 || lcfg.MaxTokens != 1024 || lcfg.SystemPrompt != "" || lcfg.UserPrompt != "hi" || lcfg.ModelConfigID != 1 {
		t.Errorf("llm config = %+v", lcfg)
	}

	http := byID["h"]
	if http.Name != "HTTP 请求" || http.TimeoutMs != 30000 || http.Retry != (Retry{MaxAttempts: 1, BackoffMs: 500}) {
		t.Errorf("http node = %+v", http)
	}
	hcfg := http.Config.(*HTTPConfig)
	if hcfg.BodyType != BodyTypeNone || !hcfg.FailOnHTTPError || hcfg.URL != "https://example.com" || hcfg.Method != "GET" {
		t.Errorf("http config = %+v", hcfg)
	}

	kn := byID["k"]
	if kn.Name != "知识库检索" || kn.TimeoutMs != 30000 {
		t.Errorf("knowledge node = %+v", kn)
	}
	kcfg := kn.Config.(*KnowledgeConfig)
	if kcfg.TopK != 4 || kcfg.ScoreThreshold != 0 || kcfg.Query != "{{ s.q }}" {
		t.Errorf("knowledge config = %+v", kcfg)
	}

	agnt := byID["a"]
	if agnt.Name != "Agent 工具调用" || agnt.TimeoutMs != 180000 || agnt.Retry != (Retry{MaxAttempts: 1, BackoffMs: 500}) {
		t.Errorf("agent node = %+v", agnt)
	}
	acfg := agnt.Config.(*AgentConfig)
	if acfg.ModelConfigID != 1 || acfg.UserPrompt != "hi" || acfg.SystemPrompt != "" ||
		acfg.Temperature != 0.7 || acfg.MaxTokens != 1024 || acfg.MaxIterations != 5 ||
		len(acfg.Tools) != 0 {
		t.Errorf("agent config = %+v", acfg)
	}

	jp := byID["j"]
	if jp.Name != "JSON 解析" || jp.TimeoutMs != 5000 || jp.Retry != (Retry{MaxAttempts: 1, BackoffMs: 500}) {
		t.Errorf("json_parse node = %+v", jp)
	}
	jcfg, ok := jp.Config.(*JSONParseConfig)
	if !ok || jcfg.Input != "{{ s.q }}" || jcfg.Path != "a.b[0]" {
		t.Errorf("json_parse config = %#v", jp.Config)
	}

	hap := byID["approval"]
	if hap.Name != "人工审批" || hap.TimeoutMs != 300000 || hap.Retry != (Retry{MaxAttempts: 1, BackoffMs: 500}) {
		t.Errorf("human_approval node = %+v", hap)
	}
	hacfg, ok := hap.Config.(*HumanApprovalConfig)
	if !ok || hacfg.Title != "确认 {{ s.q }}" || hacfg.Description != "" {
		t.Errorf("human_approval config = %#v", hap.Config)
	}

	codeNode := byID["code1"]
	if codeNode.Name != "代码执行" || codeNode.TimeoutMs != 5000 || codeNode.Retry != (Retry{MaxAttempts: 1, BackoffMs: 500}) {
		t.Errorf("code node = %+v", codeNode)
	}
	ccfg, ok := codeNode.Config.(*CodeConfig)
	if !ok || ccfg.Input != "{{ s.q }}" || ccfg.Code != "return input;" {
		t.Errorf("code config = %#v", codeNode.Config)
	}

	cond := byID["c"]
	if cond.Name != "条件判断" || cond.TimeoutMs != 5000 || cond.Retry != (Retry{MaxAttempts: 1, BackoffMs: 500}) {
		t.Errorf("condition node = %+v", cond)
	}
	if len(cond.Config.(*ConditionConfig).Expression) == 0 {
		t.Error("condition expression empty")
	}

	end := byID["e"]
	if end.Name != "结束" || end.TimeoutMs != 5000 {
		t.Errorf("end node = %+v", end)
	}
}

func TestParseComplexConfigs(t *testing.T) {
	t.Parallel()
	raw := marshal(t, map[string]any{
		"schemaVersion": 1,
		"nodes": []any{
			map[string]any{
				"id": "s", "type": "start",
				"config": map[string]any{"inputs": []any{
					map[string]any{"name": "question", "type": "string", "required": true, "description": "问题"},
					map[string]any{"name": "topK", "type": "number", "default": 3},
					map[string]any{"name": "opts", "type": "object", "default": map[string]any{"a": 1}},
					map[string]any{"name": "tags", "type": "array", "default": []any{"x"}},
					map[string]any{"name": "flag", "type": "boolean", "required": true, "default": nil},
				}},
			},
			map[string]any{
				"id": "h", "type": "http",
				"config": map[string]any{
					"method": "POST",
					"url":    "https://api.example.com/orders/{{ s.question }}",
					"headers": []any{
						map[string]any{"key": "Authorization", "value": "Bearer {{ s.question }}"},
					},
					"query": []any{
						map[string]any{"key": "detail", "value": "true"},
					},
					"bodyType":        "json",
					"body":            map[string]any{"q": "{{ s.question }}", "n": 1, "nested": []any{"{{ s.question }}"}},
					"failOnHttpError": false,
				},
			},
			map[string]any{
				"id": "h2", "type": "http",
				"config": map[string]any{"method": "PUT", "url": "{{ s.question }}", "bodyType": "text", "body": "hello {{ s.question }}"},
			},
			map[string]any{
				"id": "h3", "type": "http",
				"config": map[string]any{"method": "DELETE", "url": "http://example.com", "bodyType": "form", "body": []any{map[string]any{"key": "a", "value": "{{ s.question }}"}}},
			},
		},
		"edges": []any{},
	})
	def, errs := Parse(raw)
	if len(errs) != 0 {
		t.Fatalf("Parse() errors = %+v", errs)
	}
	startCfg := def.Nodes[0].Config.(*StartConfig)
	if len(startCfg.Inputs) != 5 {
		t.Fatalf("inputs = %+v", startCfg.Inputs)
	}
	if string(startCfg.Inputs[1].Default) != "3" || !startCfg.Inputs[1].HasNonNullDefault() {
		t.Errorf("number default = %q", startCfg.Inputs[1].Default)
	}
	if string(startCfg.Inputs[4].Default) != "null" || startCfg.Inputs[4].HasNonNullDefault() {
		t.Errorf("null default = %q", startCfg.Inputs[4].Default)
	}

	hcfg := def.Nodes[1].Config.(*HTTPConfig)
	if hcfg.Method != "POST" || hcfg.BodyType != BodyTypeJSON || hcfg.FailOnHTTPError || len(hcfg.Headers) != 1 || len(hcfg.Query) != 1 {
		t.Fatalf("http config = %+v", hcfg)
	}
	if hcfg.Headers[0].Key != "Authorization" || hcfg.Headers[0].Value != "Bearer {{ s.question }}" {
		t.Errorf("headers = %+v", hcfg.Headers)
	}
	if !json.Valid(hcfg.BodyRaw) || !strings.Contains(string(hcfg.BodyRaw), "{{ s.question }}") {
		t.Errorf("body = %s", hcfg.BodyRaw)
	}
	h2 := def.Nodes[2].Config.(*HTTPConfig)
	if h2.BodyType != BodyTypeText || h2.TextBody != "hello {{ s.question }}" || !h2.FailOnHTTPError {
		t.Errorf("h2 = %+v", h2)
	}
	h3 := def.Nodes[3].Config.(*HTTPConfig)
	if h3.BodyType != BodyTypeForm || len(h3.Form) != 1 || h3.Form[0].Key != "a" || h3.Form[0].Value != "{{ s.question }}" {
		t.Errorf("h3 = %+v", h3)
	}
}

func TestParseStructuralErrors(t *testing.T) {
	t.Parallel()
	validNode := startNode("s")
	tests := []struct {
		name    string
		raw     string
		code    string
		pathSub string
	}{
		{name: "invalid json", raw: `{bad`, code: CodeSchemaInvalid},
		{name: "top level array", raw: `[]`, code: CodeSchemaInvalid},
		{name: "top level null", raw: `null`, code: CodeSchemaInvalid},
		{name: "unknown top field", raw: `{"schemaVersion":1,"nodes":[],"edges":[],"extra":1}`, code: CodeSchemaInvalid, pathSub: "extra"},
		{name: "missing schemaVersion", raw: `{"nodes":[],"edges":[]}`, code: CodeSchemaInvalid, pathSub: "schemaVersion"},
		{name: "schemaVersion 2", raw: `{"schemaVersion":2,"nodes":[],"edges":[]}`, code: CodeSchemaInvalid, pathSub: "schemaVersion"},
		{name: "schemaVersion string", raw: `{"schemaVersion":"1","nodes":[],"edges":[]}`, code: CodeSchemaInvalid, pathSub: "schemaVersion"},
		{name: "nodes not array", raw: `{"schemaVersion":1,"nodes":{},"edges":[]}`, code: CodeSchemaInvalid, pathSub: "nodes"},
		{name: "nodes null", raw: `{"schemaVersion":1,"nodes":null,"edges":[]}`, code: CodeSchemaInvalid, pathSub: "nodes"},
		{name: "missing edges", raw: `{"schemaVersion":1,"nodes":[]}`, code: CodeSchemaInvalid, pathSub: "edges"},
		{name: "node not object", raw: `{"schemaVersion":1,"nodes":[1],"edges":[]}`, code: CodeSchemaInvalid, pathSub: "nodes[0]"},
		{name: "node missing id", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{map[string]any{"type": "start", "config": map[string]any{}}}, "edges": []any{}})), code: CodeSchemaInvalid, pathSub: "nodes[0].id"},
		{name: "node id number", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{map[string]any{"id": 1, "type": "start", "config": map[string]any{}}}, "edges": []any{}})), code: CodeSchemaInvalid, pathSub: "nodes[0].id"},
		{name: "node missing type", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{map[string]any{"id": "s", "config": map[string]any{}}}, "edges": []any{}})), code: CodeSchemaInvalid, pathSub: "nodes[0].type"},
		{name: "node unknown field", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{map[string]any{"id": "s", "type": "start", "foo": 1, "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}}}}, "edges": []any{}})), code: CodeSchemaInvalid, pathSub: "nodes[0].foo"},
		{name: "node name wrong type", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{map[string]any{"id": "s", "type": "start", "name": 5, "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}}}}, "edges": []any{}})), code: CodeSchemaInvalid, pathSub: "nodes[0].name"},
		{name: "position wrong type", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{map[string]any{"id": "s", "type": "start", "position": "here", "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}}}}, "edges": []any{}})), code: CodeSchemaInvalid, pathSub: "nodes[0].position"},
		{name: "position missing y", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{map[string]any{"id": "s", "type": "start", "position": map[string]any{"x": 1}, "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}}}}, "edges": []any{}})), code: CodeSchemaInvalid, pathSub: "nodes[0].position"},
		{name: "position unknown field", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{map[string]any{"id": "s", "type": "start", "position": map[string]any{"x": 1, "y": 2, "z": 3}, "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}}}}, "edges": []any{}})), code: CodeSchemaInvalid, pathSub: "nodes[0].position.z"},
		{name: "position coord string", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{map[string]any{"id": "s", "type": "start", "position": map[string]any{"x": "a", "y": 2}, "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}}}}, "edges": []any{}})), code: CodeSchemaInvalid, pathSub: "nodes[0].position.x"},
		{name: "timeout wrong type", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{map[string]any{"id": "s", "type": "start", "timeoutMs": "5s", "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}}}}, "edges": []any{}})), code: CodeSchemaInvalid, pathSub: "nodes[0].timeoutMs"},
		{name: "edge not object", raw: `{"schemaVersion":1,"nodes":[],"edges":[1]}`, code: CodeSchemaInvalid, pathSub: "edges[0]"},
		{name: "edge missing target", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{validNode}, "edges": []any{map[string]any{"id": "e", "source": "s", "sourceHandle": "out", "targetHandle": "in"}}})), code: CodeSchemaInvalid, pathSub: "edges[0].target"},
		{name: "edge field wrong type", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{validNode}, "edges": []any{map[string]any{"id": 1, "source": "s", "sourceHandle": "out", "target": "s", "targetHandle": "in"}}})), code: CodeSchemaInvalid, pathSub: "edges[0].id"},
		{name: "edge unknown field", raw: string(marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{validNode}, "edges": []any{map[string]any{"id": "e", "source": "s", "sourceHandle": "out", "target": "s", "targetHandle": "in", "foo": 1}}})), code: CodeSchemaInvalid, pathSub: "edges[0].foo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, errs := Parse([]byte(tt.raw))
			if !hasErr(errs, tt.code, tt.pathSub, "") {
				t.Errorf("Parse() errors = %+v, want code=%s path containing %q", errs, tt.code, tt.pathSub)
			}
		})
	}
}

func TestParseNodeConfigErrors(t *testing.T) {
	t.Parallel()
	longStr := strings.Repeat("a", 101)
	tests := []struct {
		name    string
		node    map[string]any
		code    string
		pathSub string
	}{
		// common node fields
		{name: "long name", node: map[string]any{"id": "s", "type": "start", "name": strings.Repeat("名", 51), "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}}}, code: CodeInvalidConfig, pathSub: "name"},
		{name: "timeout too small", node: map[string]any{"id": "s", "type": "start", "timeoutMs": 999, "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}}}, code: CodeInvalidConfig, pathSub: "timeoutMs"},
		{name: "timeout too large", node: map[string]any{"id": "s", "type": "start", "timeoutMs": 300001, "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}}}, code: CodeInvalidConfig, pathSub: "timeoutMs"},
		{name: "retry on start", node: map[string]any{"id": "s", "type": "start", "retry": map[string]any{}, "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}}}, code: CodeInvalidConfig, pathSub: "retry"},
		{name: "retry max attempts too high", node: map[string]any{"id": "l", "type": "llm", "retry": map[string]any{"maxAttempts": 4}, "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi"}}, code: CodeInvalidConfig, pathSub: "retry.maxAttempts"},
		{name: "retry backoff too small", node: map[string]any{"id": "l", "type": "llm", "retry": map[string]any{"backoffMs": 50}, "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi"}}, code: CodeInvalidConfig, pathSub: "retry.backoffMs"},
		{name: "retry max attempts wrong type", node: map[string]any{"id": "l", "type": "llm", "retry": map[string]any{"maxAttempts": "2"}, "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi"}}, code: CodeInvalidConfig, pathSub: "retry.maxAttempts"},
		{name: "retry unknown field", node: map[string]any{"id": "l", "type": "llm", "retry": map[string]any{"jitter": true}, "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi"}}, code: CodeInvalidConfig, pathSub: "retry.jitter"},
		{name: "config missing", node: map[string]any{"id": "s", "type": "start"}, code: CodeInvalidConfig, pathSub: "config"},
		{name: "config not object", node: map[string]any{"id": "s", "type": "start", "config": []any{}}, code: CodeInvalidConfig, pathSub: "config"},
		{name: "config null", node: map[string]any{"id": "s", "type": "start", "config": nil}, code: CodeInvalidConfig, pathSub: "config"},

		// start
		{name: "start missing inputs", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{}}, code: CodeInvalidConfig, pathSub: "inputs"},
		{name: "start empty inputs", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{}}}, code: CodeInvalidConfig, pathSub: "inputs"},
		{name: "start inputs not array", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": map[string]any{}}}, code: CodeInvalidConfig, pathSub: "inputs"},
		{name: "start input not object", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{"q"}}}, code: CodeInvalidConfig, pathSub: "inputs[0]"},
		{name: "start input unknown field", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string", "x": 1}}}}, code: CodeInvalidConfig, pathSub: "inputs[0].x"},
		{name: "start input missing name", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"type": "string"}}}}, code: CodeInvalidConfig, pathSub: "inputs[0].name"},
		{name: "start input invalid name", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"name": "1q", "type": "string"}}}}, code: CodeInvalidConfig, pathSub: "inputs[0].name"},
		{name: "start input reserved name run", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"name": "run", "type": "string"}}}}, code: CodeInvalidConfig, pathSub: "inputs[0].name"},
		{name: "start input duplicate name", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{
			map[string]any{"name": "q", "type": "string"}, map[string]any{"name": "q", "type": "number"},
		}}}, code: CodeInvalidConfig, pathSub: "inputs[1].name"},
		{name: "start input missing type", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"name": "q"}}}}, code: CodeInvalidConfig, pathSub: "inputs[0].type"},
		{name: "start input bad type", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "date"}}}}, code: CodeInvalidConfig, pathSub: "inputs[0].type"},
		{name: "start input required wrong type", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string", "required": "yes"}}}}, code: CodeInvalidConfig, pathSub: "inputs[0].required"},
		{name: "start input default wrong type", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "number", "default": "not-number"}}}}, code: CodeInvalidConfig, pathSub: "inputs[0].default"},
		{name: "start input required with default", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string", "required": true, "default": "x"}}}}, code: CodeInvalidConfig, pathSub: "inputs[0].default"},
		{name: "start input description too long", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string", "description": strings.Repeat("a", 201)}}}}, code: CodeInvalidConfig, pathSub: "inputs[0].description"},
		{name: "start input description wrong type", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string", "description": 5}}}}, code: CodeInvalidConfig, pathSub: "inputs[0].description"},
		{name: "start unknown config field", node: map[string]any{"id": "s", "type": "start", "config": map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string"}}, "extra": 1}}, code: CodeInvalidConfig, pathSub: "config.extra"},

		// end
		{name: "end missing outputs", node: map[string]any{"id": "e", "type": "end", "config": map[string]any{}}, code: CodeInvalidConfig, pathSub: "outputs"},
		{name: "end empty outputs", node: map[string]any{"id": "e", "type": "end", "config": map[string]any{"outputs": []any{}}}, code: CodeInvalidConfig, pathSub: "outputs"},
		{name: "end outputs not array", node: map[string]any{"id": "e", "type": "end", "config": map[string]any{"outputs": "x"}}, code: CodeInvalidConfig, pathSub: "outputs"},
		{name: "end output not object", node: map[string]any{"id": "e", "type": "end", "config": map[string]any{"outputs": []any{1}}}, code: CodeInvalidConfig, pathSub: "outputs[0]"},
		{name: "end output unknown field", node: map[string]any{"id": "e", "type": "end", "config": map[string]any{"outputs": []any{map[string]any{"name": "r", "value": "x", "foo": 1}}}}, code: CodeInvalidConfig, pathSub: "outputs[0].foo"},
		{name: "end output missing name", node: map[string]any{"id": "e", "type": "end", "config": map[string]any{"outputs": []any{map[string]any{"value": "x"}}}}, code: CodeInvalidConfig, pathSub: "outputs[0].name"},
		{name: "end output bad name", node: map[string]any{"id": "e", "type": "end", "config": map[string]any{"outputs": []any{map[string]any{"name": "bad-name", "value": "x"}}}}, code: CodeInvalidConfig, pathSub: "outputs[0].name"},
		{name: "end output duplicate name", node: map[string]any{"id": "e", "type": "end", "config": map[string]any{"outputs": []any{map[string]any{"name": "r", "value": "x"}, map[string]any{"name": "r", "value": "y"}}}}, code: CodeInvalidConfig, pathSub: "outputs[1].name"},
		{name: "end output missing value", node: map[string]any{"id": "e", "type": "end", "config": map[string]any{"outputs": []any{map[string]any{"name": "r"}}}}, code: CodeInvalidConfig, pathSub: "outputs[0].value"},
		{name: "end output value wrong type", node: map[string]any{"id": "e", "type": "end", "config": map[string]any{"outputs": []any{map[string]any{"name": "r", "value": 5}}}}, code: CodeInvalidConfig, pathSub: "outputs[0].value"},
		{name: "end output value too long", node: map[string]any{"id": "e", "type": "end", "config": map[string]any{"outputs": []any{map[string]any{"name": "r", "value": strings.Repeat("a", 2001)}}}}, code: CodeInvalidConfig, pathSub: "outputs[0].value"},

		// llm
		{name: "llm missing modelConfigId", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"userPrompt": "hi"}}, code: CodeInvalidConfig, pathSub: "modelConfigId"},
		{name: "llm zero modelConfigId", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 0, "userPrompt": "hi"}}, code: CodeInvalidConfig, pathSub: "modelConfigId"},
		{name: "llm non-int modelConfigId", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": "1", "userPrompt": "hi"}}, code: CodeInvalidConfig, pathSub: "modelConfigId"},
		{name: "llm missing userPrompt", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 1}}, code: CodeInvalidConfig, pathSub: "userPrompt"},
		{name: "llm userPrompt wrong type", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 1, "userPrompt": 5}}, code: CodeInvalidConfig, pathSub: "userPrompt"},
		{name: "llm userPrompt too long", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 1, "userPrompt": strings.Repeat("a", 8001)}}, code: CodeInvalidConfig, pathSub: "userPrompt"},
		{name: "llm systemPrompt too long", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi", "systemPrompt": strings.Repeat("a", 8001)}}, code: CodeInvalidConfig, pathSub: "systemPrompt"},
		{name: "llm systemPrompt wrong type", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi", "systemPrompt": 1}}, code: CodeInvalidConfig, pathSub: "systemPrompt"},
		{name: "llm temperature too high", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi", "temperature": 2.1}}, code: CodeInvalidConfig, pathSub: "temperature"},
		{name: "llm temperature negative", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi", "temperature": -0.1}}, code: CodeInvalidConfig, pathSub: "temperature"},
		{name: "llm temperature wrong type", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi", "temperature": "hot"}}, code: CodeInvalidConfig, pathSub: "temperature"},
		{name: "llm maxTokens zero", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi", "maxTokens": 0}}, code: CodeInvalidConfig, pathSub: "maxTokens"},
		{name: "llm maxTokens too large", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi", "maxTokens": 8193}}, code: CodeInvalidConfig, pathSub: "maxTokens"},
		{name: "llm maxTokens wrong type", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi", "maxTokens": "1024"}}, code: CodeInvalidConfig, pathSub: "maxTokens"},
		{name: "llm unknown config field", node: map[string]any{"id": "l", "type": "llm", "config": map[string]any{"modelConfigId": 1, "userPrompt": "hi", "topP": 0.9}}, code: CodeInvalidConfig, pathSub: "topP"},

		// condition
		{name: "condition missing expression", node: map[string]any{"id": "c", "type": "condition", "config": map[string]any{}}, code: CodeInvalidConfig, pathSub: "expression"},
		{name: "condition null expression", node: map[string]any{"id": "c", "type": "condition", "config": map[string]any{"expression": nil}}, code: CodeInvalidConfig, pathSub: "expression"},
		{name: "condition unknown config field", node: map[string]any{"id": "c", "type": "condition", "config": map[string]any{"expression": map[string]any{}, "x": 1}}, code: CodeInvalidConfig, pathSub: "x"},

		// http
		{name: "http missing method", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"url": "https://x"}}, code: CodeInvalidConfig, pathSub: "method"},
		{name: "http bad method", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "get", "url": "https://x"}}, code: CodeInvalidConfig, pathSub: "method"},
		{name: "http missing url", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET"}}, code: CodeInvalidConfig, pathSub: "url"},
		{name: "http empty url", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": ""}}, code: CodeInvalidConfig, pathSub: "url"},
		{name: "http ftp url", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "ftp://example.com"}}, code: CodeInvalidConfig, pathSub: "url"},
		{name: "http relative url", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "/api/x"}}, code: CodeInvalidConfig, pathSub: "url"},
		{name: "http url too long", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://" + strings.Repeat("a", 2000)}}, code: CodeInvalidConfig, pathSub: "url"},
		{name: "http headers not array", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "headers": map[string]any{}}}, code: CodeInvalidConfig, pathSub: "headers"},
		{name: "http header not object", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "headers": []any{"x"}}}, code: CodeInvalidConfig, pathSub: "headers[0]"},
		{name: "http header unknown field", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "headers": []any{map[string]any{"key": "X", "value": "1", "z": 1}}}}, code: CodeInvalidConfig, pathSub: "headers[0].z"},
		{name: "http header missing key", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "headers": []any{map[string]any{"value": "1"}}}}, code: CodeInvalidConfig, pathSub: "headers[0].key"},
		{name: "http header empty key", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "headers": []any{map[string]any{"key": "", "value": "1"}}}}, code: CodeInvalidConfig, pathSub: "headers[0].key"},
		{name: "http header key too long", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "headers": []any{map[string]any{"key": longStr, "value": "1"}}}}, code: CodeInvalidConfig, pathSub: "headers[0].key"},
		{name: "http header Host forbidden", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "headers": []any{map[string]any{"key": "Host", "value": "evil"}}}}, code: CodeInvalidConfig, pathSub: "headers[0].key"},
		{name: "http header content-length forbidden", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "headers": []any{map[string]any{"key": "content-length", "value": "1"}}}}, code: CodeInvalidConfig, pathSub: "headers[0].key"},
		{name: "http header missing value", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "headers": []any{map[string]any{"key": "X"}}}}, code: CodeInvalidConfig, pathSub: "headers[0].value"},
		{name: "http header value wrong type", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "headers": []any{map[string]any{"key": "X", "value": 1}}}}, code: CodeInvalidConfig, pathSub: "headers[0].value"},
		{name: "http too many headers", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "headers": manyKeyValues(21)}}, code: CodeInvalidConfig, pathSub: "headers"},
		{name: "http query not array", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "query": "x"}}, code: CodeInvalidConfig, pathSub: "query"},
		{name: "http query empty key", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "query": []any{map[string]any{"key": "", "value": "1"}}}}, code: CodeInvalidConfig, pathSub: "query[0].key"},
		{name: "http query value wrong type", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "query": []any{map[string]any{"key": "a", "value": nil}}}}, code: CodeInvalidConfig, pathSub: "query[0].value"},
		{name: "http too many query", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "query": manyKeyValues(21)}}, code: CodeInvalidConfig, pathSub: "query"},
		{name: "http bad bodyType", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "bodyType": "xml"}}, code: CodeInvalidConfig, pathSub: "bodyType"},
		{name: "http bodyType wrong type", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "bodyType": 1}}, code: CodeInvalidConfig, pathSub: "bodyType"},
		{name: "http body with none", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "body": "x"}}, code: CodeInvalidConfig, pathSub: "body"},
		{name: "http json body missing", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "POST", "url": "https://x", "bodyType": "json"}}, code: CodeInvalidConfig, pathSub: "body"},
		{name: "http text body missing", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "POST", "url": "https://x", "bodyType": "text"}}, code: CodeInvalidConfig, pathSub: "body"},
		{name: "http text body not string", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "POST", "url": "https://x", "bodyType": "text", "body": map[string]any{}}}, code: CodeInvalidConfig, pathSub: "body"},
		{name: "http text body too long", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "POST", "url": "https://x", "bodyType": "text", "body": strings.Repeat("a", 2001)}}, code: CodeInvalidConfig, pathSub: "body"},
		{name: "http form body not array", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "POST", "url": "https://x", "bodyType": "form", "body": "a=b"}}, code: CodeInvalidConfig, pathSub: "body"},
		{name: "http form item bad", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "POST", "url": "https://x", "bodyType": "form", "body": []any{map[string]any{"key": "a"}}}}, code: CodeInvalidConfig, pathSub: "body[0].value"},
		{name: "http failOnHttpError wrong type", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "failOnHttpError": "no"}}, code: CodeInvalidConfig, pathSub: "failOnHttpError"},
		{name: "http unknown field", node: map[string]any{"id": "h", "type": "http", "config": map[string]any{"method": "GET", "url": "https://x", "timeout": 5}}, code: CodeInvalidConfig, pathSub: "timeout"},

		// knowledge
		{name: "knowledge missing id", node: map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"query": "x"}}, code: CodeInvalidConfig, pathSub: "knowledgeBaseId"},
		{name: "knowledge zero id", node: map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"knowledgeBaseId": 0, "query": "x"}}, code: CodeInvalidConfig, pathSub: "knowledgeBaseId"},
		{name: "knowledge missing query", node: map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"knowledgeBaseId": 1}}, code: CodeInvalidConfig, pathSub: "query"},
		{name: "knowledge query wrong type", node: map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"knowledgeBaseId": 1, "query": 5}}, code: CodeInvalidConfig, pathSub: "query"},
		{name: "knowledge query too long", node: map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"knowledgeBaseId": 1, "query": strings.Repeat("a", 2001)}}, code: CodeInvalidConfig, pathSub: "query"},
		{name: "knowledge topK zero", node: map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"knowledgeBaseId": 1, "query": "x", "topK": 0}}, code: CodeInvalidConfig, pathSub: "topK"},
		{name: "knowledge topK too high", node: map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"knowledgeBaseId": 1, "query": "x", "topK": 11}}, code: CodeInvalidConfig, pathSub: "topK"},
		{name: "knowledge topK wrong type", node: map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"knowledgeBaseId": 1, "query": "x", "topK": "4"}}, code: CodeInvalidConfig, pathSub: "topK"},
		{name: "knowledge threshold negative", node: map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"knowledgeBaseId": 1, "query": "x", "scoreThreshold": -0.1}}, code: CodeInvalidConfig, pathSub: "scoreThreshold"},
		{name: "knowledge threshold too high", node: map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"knowledgeBaseId": 1, "query": "x", "scoreThreshold": 1.1}}, code: CodeInvalidConfig, pathSub: "scoreThreshold"},
		{name: "knowledge threshold wrong type", node: map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"knowledgeBaseId": 1, "query": "x", "scoreThreshold": "0"}}, code: CodeInvalidConfig, pathSub: "scoreThreshold"},
		{name: "knowledge unknown field", node: map[string]any{"id": "k", "type": "knowledge", "config": map[string]any{"knowledgeBaseId": 1, "query": "x", "filter": 1}}, code: CodeInvalidConfig, pathSub: "filter"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, errs := Parse(oneNodeDef(t, tt.node))
			if !hasErr(errs, tt.code, tt.pathSub, "") {
				t.Errorf("Parse() errors = %+v, want code=%s path containing %q", errs, tt.code, tt.pathSub)
			}
		})
	}
}

func manyKeyValues(n int) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = map[string]any{"key": "k", "value": "v"}
	}
	return out
}

func TestParseUnknownNodeTypeHasNoParseErrors(t *testing.T) {
	t.Parallel()
	raw := oneNodeDef(t, map[string]any{"id": "a", "type": "unknown_node", "config": map[string]any{"model": "x"}})
	def, errs := Parse(raw)
	if len(errs) != 0 {
		t.Errorf("Parse() errors = %+v, want none (validator reports UNKNOWN_NODE_TYPE)", errs)
	}
	if def.Nodes[0].Type != "unknown_node" || def.Nodes[0].ConfigValid || def.Nodes[0].Config != nil {
		t.Errorf("node = %+v", def.Nodes[0])
	}
	if def.Nodes[0].TimeoutMs != 5000 || def.Nodes[0].Name != "unknown_node" {
		t.Errorf("defaults for unknown type: %+v", def.Nodes[0])
	}
}

func agentNode(config map[string]any) map[string]any {
	return map[string]any{"id": "a", "type": "agent", "config": config}
}

func TestParseAgentConfig(t *testing.T) {
	t.Parallel()
	raw := oneNodeDef(t, agentNode(map[string]any{
		"modelConfigId": 3,
		"systemPrompt":  "sys {{ s.q }}",
		"userPrompt":    "{{ s.q }}",
		"temperature":   0.3,
		"maxTokens":     256,
		"maxIterations": 7,
		"tools": []any{
			map[string]any{
				"type": "knowledge", "name": "search_policy",
				"description": "检索政策", "knowledgeBaseId": 9,
			},
			map[string]any{
				"type": "http", "name": "query_order",
				"description": "查询订单", "method": "GET",
				"url":      "https://api.example.com/orders/{{ s.q }}",
				"query":    []any{map[string]any{"key": "orderId", "value": "{{ s.q }}"}},
				"bodyType": "none",
			},
		},
	}))
	raw = marshal(t, map[string]any{
		"schemaVersion": 1,
		"nodes": []any{
			map[string]any{"id": "a", "type": "agent", "retry": map[string]any{"maxAttempts": 2, "backoffMs": 1000}, "config": map[string]any{
				"modelConfigId": 3,
				"systemPrompt":  "sys {{ s.q }}",
				"userPrompt":    "{{ s.q }}",
				"temperature":   0.3,
				"maxTokens":     256,
				"maxIterations": 7,
				"tools": []any{
					map[string]any{
						"type": "knowledge", "name": "search_policy",
						"description": "检索政策", "knowledgeBaseId": 9,
					},
					map[string]any{
						"type": "http", "name": "query_order",
						"description": "查询订单", "method": "GET",
						"url":      "https://api.example.com/orders/{{ s.q }}",
						"query":    []any{map[string]any{"key": "orderId", "value": "{{ s.q }}"}},
						"bodyType": "none",
					},
				},
			}},
		},
		"edges": []any{},
	})
	def, errs := Parse(raw)
	if len(errs) != 0 {
		t.Fatalf("Parse() errors = %+v", errs)
	}
	if def.Nodes[0].Retry != (Retry{MaxAttempts: 2, BackoffMs: 1000}) {
		t.Errorf("agent retry = %+v", def.Nodes[0].Retry)
	}
	cfg := def.Nodes[0].Config.(*AgentConfig)
	if cfg.ModelConfigID != 3 || cfg.SystemPrompt != "sys {{ s.q }}" || cfg.UserPrompt != "{{ s.q }}" ||
		cfg.Temperature != 0.3 || cfg.MaxTokens != 256 || cfg.MaxIterations != 7 || len(cfg.Tools) != 2 {
		t.Fatalf("agent config = %+v", cfg)
	}
	kn := cfg.Tools[0]
	if kn.Type != AgentToolTypeKnowledge || kn.Name != "search_policy" || kn.Description != "检索政策" ||
		kn.Knowledge == nil || kn.Knowledge.KnowledgeBaseID != 9 || kn.Knowledge.TopK != 4 || kn.Knowledge.ScoreThreshold != 0 ||
		kn.HTTP != nil {
		t.Errorf("knowledge tool = %+v", kn)
	}
	ht := cfg.Tools[1]
	if ht.Type != AgentToolTypeHTTP || ht.Name != "query_order" || ht.Description != "查询订单" || ht.HTTP == nil ||
		ht.HTTP.Method != "GET" || ht.HTTP.URL != "https://api.example.com/orders/{{ s.q }}" ||
		ht.HTTP.BodyType != BodyTypeNone || !ht.HTTP.FailOnHTTPError || len(ht.HTTP.Query) != 1 {
		t.Errorf("http tool = %+v", ht)
	}
}

func TestParseAgentConfigErrors(t *testing.T) {
	t.Parallel()
	validConfig := func() map[string]any {
		return map[string]any{"modelConfigId": 1, "userPrompt": "hi"}
	}
	validTool := func(toolType string) map[string]any {
		if toolType == "knowledge" {
			return map[string]any{"type": "knowledge", "name": "kb", "description": "d", "knowledgeBaseId": 1}
		}
		return map[string]any{"type": "http", "name": "h", "description": "d", "method": "GET", "url": "https://example.com"}
	}
	tests := []struct {
		name    string
		cfg     map[string]any
		pathSub string
	}{
		{name: "missing modelConfigId", cfg: map[string]any{"userPrompt": "hi"}, pathSub: "modelConfigId"},
		{name: "zero modelConfigId", cfg: map[string]any{"modelConfigId": 0, "userPrompt": "hi"}, pathSub: "modelConfigId"},
		{name: "missing userPrompt", cfg: map[string]any{"modelConfigId": 1}, pathSub: "userPrompt"},
		{name: "userPrompt wrong type", cfg: map[string]any{"modelConfigId": 1, "userPrompt": 5}, pathSub: "userPrompt"},
		{name: "userPrompt too long", cfg: map[string]any{"modelConfigId": 1, "userPrompt": strings.Repeat("a", 8001)}, pathSub: "userPrompt"},
		{name: "systemPrompt too long", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "systemPrompt": strings.Repeat("a", 8001)}, pathSub: "systemPrompt"},
		{name: "temperature negative", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "temperature": -0.1}, pathSub: "temperature"},
		{name: "temperature too high", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "temperature": 2.1}, pathSub: "temperature"},
		{name: "temperature wrong type", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "temperature": "0.5"}, pathSub: "temperature"},
		{name: "maxTokens zero", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "maxTokens": 0}, pathSub: "maxTokens"},
		{name: "maxTokens too high", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "maxTokens": 8193}, pathSub: "maxTokens"},
		{name: "maxTokens wrong type", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "maxTokens": "1"}, pathSub: "maxTokens"},
		{name: "maxIterations zero", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "maxIterations": 0}, pathSub: "maxIterations"},
		{name: "maxIterations too high", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "maxIterations": 11}, pathSub: "maxIterations"},
		{name: "maxIterations wrong type", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "maxIterations": 1.5}, pathSub: "maxIterations"},
		{name: "tools not array", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": map[string]any{}}, pathSub: "tools"},
		{name: "too many tools", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			validTool("http"), validTool("http"), validTool("http"), validTool("http"), validTool("http"), validTool("http"),
		}}, pathSub: "tools"},
		{name: "tool not object", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{1}}, pathSub: "tools[0]"},
		{name: "tool missing name", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "knowledge", "description": "d", "knowledgeBaseId": 1},
		}}, pathSub: "tools[0].name"},
		{name: "tool invalid name", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "knowledge", "name": "bad-name", "description": "d", "knowledgeBaseId": 1},
		}}, pathSub: "tools[0].name"},
		{name: "tool duplicate name", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			validTool("knowledge"), validTool("knowledge"),
		}}, pathSub: "tools[1].name"},
		{name: "tool missing description", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "knowledge", "name": "kb", "knowledgeBaseId": 1},
		}}, pathSub: "tools[0].description"},
		{name: "tool empty description", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "knowledge", "name": "kb", "description": "", "knowledgeBaseId": 1},
		}}, pathSub: "tools[0].description"},
		{name: "tool long description", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "knowledge", "name": "kb", "description": strings.Repeat("a", 201), "knowledgeBaseId": 1},
		}}, pathSub: "tools[0].description"},
		{name: "tool missing type", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"name": "t", "description": "d"},
		}}, pathSub: "tools[0].type"},
		{name: "tool unknown type", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "code", "name": "t", "description": "d"},
		}}, pathSub: "tools[0].type"},
		{name: "unknown agent config field", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "foo": 1}, pathSub: "config.foo"},
		{name: "knowledge missing kb id", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "knowledge", "name": "kb", "description": "d"},
		}}, pathSub: "tools[0].knowledgeBaseId"},
		{name: "knowledge zero kb id", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "knowledge", "name": "kb", "description": "d", "knowledgeBaseId": 0},
		}}, pathSub: "tools[0].knowledgeBaseId"},
		{name: "knowledge topK low", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "knowledge", "name": "kb", "description": "d", "knowledgeBaseId": 1, "topK": 0},
		}}, pathSub: "tools[0].topK"},
		{name: "knowledge topK high", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "knowledge", "name": "kb", "description": "d", "knowledgeBaseId": 1, "topK": 11},
		}}, pathSub: "tools[0].topK"},
		{name: "knowledge threshold low", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "knowledge", "name": "kb", "description": "d", "knowledgeBaseId": 1, "scoreThreshold": -0.1},
		}}, pathSub: "tools[0].scoreThreshold"},
		{name: "knowledge threshold high", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "knowledge", "name": "kb", "description": "d", "knowledgeBaseId": 1, "scoreThreshold": 1.1},
		}}, pathSub: "tools[0].scoreThreshold"},
		{name: "knowledge unknown field", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "knowledge", "name": "kb", "description": "d", "knowledgeBaseId": 1, "url": "x"},
		}}, pathSub: "tools[0].url"},
		{name: "http missing method", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "http", "name": "h", "description": "d", "url": "https://example.com"},
		}}, pathSub: "tools[0].method"},
		{name: "http invalid method", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "http", "name": "h", "description": "d", "method": "OPTIONS", "url": "https://example.com"},
		}}, pathSub: "tools[0].method"},
		{name: "http missing url", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "http", "name": "h", "description": "d", "method": "GET"},
		}}, pathSub: "tools[0].url"},
		{name: "http body with none", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "http", "name": "h", "description": "d", "method": "POST", "url": "https://example.com", "body": "x"},
		}}, pathSub: "tools[0].body"},
		{name: "http forbidden header", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "http", "name": "h", "description": "d", "method": "GET", "url": "https://example.com",
				"headers": []any{map[string]any{"key": "Host", "value": "x"}}},
		}}, pathSub: "tools[0].headers[0].key"},
		{name: "http unknown field", cfg: map[string]any{"modelConfigId": 1, "userPrompt": "hi", "tools": []any{
			map[string]any{"type": "http", "name": "h", "description": "d", "method": "GET", "url": "https://example.com", "knowledgeBaseId": 1},
		}}, pathSub: "tools[0].knowledgeBaseId"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, errs := Parse(oneNodeDef(t, agentNode(tt.cfg)))
			if !hasErr(errs, CodeInvalidConfig, tt.pathSub, "") {
				t.Errorf("Parse() errors = %+v, want INVALID_CONFIG path containing %q", errs, tt.pathSub)
			}
		})
	}
	// Explicit nulls fall back to defaults; tools may be omitted/null.
	cfg := validConfig()
	cfg["tools"] = nil
	if _, errs := Parse(oneNodeDef(t, agentNode(cfg))); len(errs) != 0 {
		t.Errorf("Parse(agent with null tools) errors = %+v, want none", errs)
	}
}

func TestParseSizeExceeded(t *testing.T) {
	t.Parallel()
	t.Run("definition larger than 512KB", func(t *testing.T) {
		raw := append(DefaultDefinition(), []byte(strings.Repeat(" ", MaxDefinitionBytes))...)
		_, errs := Parse(raw)
		if !hasErr(errs, CodeSizeExceeded, "", "") {
			t.Errorf("errors = %+v, want SIZE_EXCEEDED", errs)
		}
	})

	t.Run("too many nodes", func(t *testing.T) {
		nodes := make([]any, MaxNodes+1)
		for i := range nodes {
			nodes[i] = startNode("n" + strings.Repeat("x", 0))
		}
		raw := marshal(t, map[string]any{"schemaVersion": 1, "nodes": nodes, "edges": []any{}})
		_, errs := Parse(raw)
		if !hasErr(errs, CodeSizeExceeded, "nodes", "") {
			t.Errorf("errors = %+v, want SIZE_EXCEEDED on nodes", errs)
		}
	})

	t.Run("too many edges", func(t *testing.T) {
		edges := make([]any, MaxEdges+1)
		for i := range edges {
			edges[i] = map[string]any{"id": "e", "source": "a", "sourceHandle": "out", "target": "b", "targetHandle": "in"}
		}
		raw := marshal(t, map[string]any{"schemaVersion": 1, "nodes": []any{startNode("a")}, "edges": edges})
		_, errs := Parse(raw)
		if !hasErr(errs, CodeSizeExceeded, "edges", "") {
			t.Errorf("errors = %+v, want SIZE_EXCEEDED on edges", errs)
		}
	})
}

func TestIDHelpers(t *testing.T) {
	t.Parallel()
	validNodeIDs := []string{"a", "start_1", "A_b9", "x" + strings.Repeat("y", 31)}
	invalidNodeIDs := []string{"", "run", "sys", "1a", "_a", "a-b", strings.Repeat("a", 33)}
	for _, id := range validNodeIDs {
		if !IsValidNodeID(id) {
			t.Errorf("IsValidNodeID(%q) = false, want true", id)
		}
	}
	for _, id := range invalidNodeIDs {
		if IsValidNodeID(id) {
			t.Errorf("IsValidNodeID(%q) = true, want false", id)
		}
	}
	if !IsValidEdgeID("e_1-a") || !IsValidEdgeID(strings.Repeat("a", 64)) {
		t.Error("valid edge IDs rejected")
	}
	for _, id := range []string{"", "bad id", "e/1", strings.Repeat("a", 65)} {
		if IsValidEdgeID(id) {
			t.Errorf("IsValidEdgeID(%q) = true, want false", id)
		}
	}
}

func TestParseErrorCap(t *testing.T) {
	t.Parallel()
	nodes := make([]any, 0, 60)
	for i := 0; i < 60; i++ {
		nodes = append(nodes, map[string]any{"id": "n", "type": "start", "config": map[string]any{}})
	}
	raw := marshal(t, map[string]any{"schemaVersion": 1, "nodes": nodes, "edges": []any{}})
	_, errs := Parse(raw)
	if len(errs) > MaxValidationErrors {
		t.Errorf("len(errs) = %d, want <= %d", len(errs), MaxValidationErrors)
	}
}

func TestParseJSONParseConfig(t *testing.T) {
	t.Parallel()
	def, errs := Parse(oneNodeDef(t, map[string]any{
		"id": "j", "type": "json_parse",
		"config": map[string]any{"input": "{{ s.q }}", "path": "items[0]._name2"},
	}))
	if len(errs) != 0 {
		t.Fatalf("Parse() errors = %+v", errs)
	}
	cfg := def.Nodes[0].Config.(*JSONParseConfig)
	if cfg.Input != "{{ s.q }}" || cfg.Path != "items[0]._name2" {
		t.Errorf("config = %+v", cfg)
	}

	// path omitted/null and empty string mean the whole JSON document.
	for _, rawPath := range []any{nil, ""} {
		def, errs := Parse(oneNodeDef(t, map[string]any{
			"id": "j", "type": "json_parse",
			"config": map[string]any{"input": "x", "path": rawPath},
		}))
		if len(errs) != 0 {
			t.Errorf("path %v: Parse() errors = %+v", rawPath, errs)
		}
		if cfg := def.Nodes[0].Config.(*JSONParseConfig); cfg.Path != "" {
			t.Errorf("path %v: cfg.Path = %q", rawPath, cfg.Path)
		}
	}
}

func TestParseJSONParseConfigErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		config  map[string]any
		pathSub string
	}{
		{name: "missing input", config: map[string]any{}, pathSub: "config.input"},
		{name: "null input", config: map[string]any{"input": nil}, pathSub: "config.input"},
		{name: "input wrong type", config: map[string]any{"input": 123}, pathSub: "config.input"},
		{name: "input too long", config: map[string]any{"input": strings.Repeat("a", 2001)}, pathSub: "config.input"},
		{name: "path wrong type", config: map[string]any{"input": "x", "path": 5}, pathSub: "config.path"},
		{name: "path too long", config: map[string]any{"input": "x", "path": strings.Repeat("a", 201)}, pathSub: "config.path"},
		{name: "path leading digit", config: map[string]any{"input": "x", "path": "1a"}, pathSub: "config.path"},
		{name: "path hyphen", config: map[string]any{"input": "x", "path": "a-b"}, pathSub: "config.path"},
		{name: "path leading dot", config: map[string]any{"input": "x", "path": ".a"}, pathSub: "config.path"},
		{name: "path trailing dot", config: map[string]any{"input": "x", "path": "a."}, pathSub: "config.path"},
		{name: "path double dot", config: map[string]any{"input": "x", "path": "a..b"}, pathSub: "config.path"},
		{name: "path empty key", config: map[string]any{"input": "x", "path": "a.[0]"}, pathSub: "config.path"},
		{name: "path negative index", config: map[string]any{"input": "x", "path": "a[-1]"}, pathSub: "config.path"},
		{name: "path unclosed bracket", config: map[string]any{"input": "x", "path": "a[0"}, pathSub: "config.path"},
		{name: "path root array", config: map[string]any{"input": "x", "path": "[0]"}, pathSub: "config.path"},
		{name: "path whitespace", config: map[string]any{"input": "x", "path": "a. b"}, pathSub: "config.path"},
		{name: "unknown config field", config: map[string]any{"input": "x", "extra": 1}, pathSub: "config.extra"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, errs := Parse(oneNodeDef(t, map[string]any{"id": "j", "type": "json_parse", "config": tt.config}))
			if !hasErr(errs, CodeInvalidConfig, tt.pathSub, "") {
				t.Errorf("Parse() errors = %+v, want INVALID_CONFIG path containing %q", errs, tt.pathSub)
			}
		})
	}

	// retry is not supported for json_parse.
	_, errs := Parse(oneNodeDef(t, map[string]any{
		"id": "j", "type": "json_parse", "retry": map[string]any{"maxAttempts": 2},
		"config": map[string]any{"input": "x"},
	}))
	if !hasErr(errs, CodeInvalidConfig, "retry", "") {
		t.Errorf("Parse(retry) errors = %+v, want INVALID_CONFIG on retry", errs)
	}
}

func TestParseHumanApprovalConfig(t *testing.T) {
	t.Parallel()
	def, errs := Parse(oneNodeDef(t, map[string]any{
		"id": "approval_1", "type": "human_approval",
		"config": map[string]any{"title": "审批 {{ s.q }}", "description": "说明 {{ s.id }}"},
	}))
	if len(errs) != 0 {
		t.Fatalf("Parse() errors = %+v", errs)
	}
	cfg := def.Nodes[0].Config.(*HumanApprovalConfig)
	if cfg.Title != "审批 {{ s.q }}" || cfg.Description != "说明 {{ s.id }}" {
		t.Errorf("config = %+v", cfg)
	}

	// description omitted or null defaults to "".
	for _, rawDesc := range []any{nil, ""} {
		def, errs := Parse(oneNodeDef(t, map[string]any{
			"id": "approval_1", "type": "human_approval",
			"config": map[string]any{"title": "title", "description": rawDesc},
		}))
		if len(errs) != 0 {
			t.Errorf("description %v: Parse() errors = %+v", rawDesc, errs)
		}
		if cfg := def.Nodes[0].Config.(*HumanApprovalConfig); cfg.Description != "" {
			t.Errorf("description %v: cfg.Description = %q", rawDesc, cfg.Description)
		}
	}
}

func TestParseHumanApprovalConfigErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		config  map[string]any
		pathSub string
	}{
		{name: "missing title", config: map[string]any{}, pathSub: "config.title"},
		{name: "null title", config: map[string]any{"title": nil}, pathSub: "config.title"},
		{name: "title wrong type", config: map[string]any{"title": 5}, pathSub: "config.title"},
		{name: "title too long", config: map[string]any{"title": strings.Repeat("a", 201)}, pathSub: "config.title"},
		{name: "description wrong type", config: map[string]any{"title": "x", "description": 5}, pathSub: "config.description"},
		{name: "description too long", config: map[string]any{"title": "x", "description": strings.Repeat("a", 2001)}, pathSub: "config.description"},
		{name: "unknown config field", config: map[string]any{"title": "x", "extra": 1}, pathSub: "config.extra"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, errs := Parse(oneNodeDef(t, map[string]any{"id": "approval_1", "type": "human_approval", "config": tt.config}))
			if !hasErr(errs, CodeInvalidConfig, tt.pathSub, "") {
				t.Errorf("Parse() errors = %+v, want INVALID_CONFIG path containing %q", errs, tt.pathSub)
			}
		})
	}

	// retry is not supported for human_approval.
	_, errs := Parse(oneNodeDef(t, map[string]any{
		"id": "approval_1", "type": "human_approval", "retry": map[string]any{"maxAttempts": 2},
		"config": map[string]any{"title": "x"},
	}))
	if !hasErr(errs, CodeInvalidConfig, "retry", "") {
		t.Errorf("Parse(retry) errors = %+v, want INVALID_CONFIG on retry", errs)
	}
}

func TestParseCodeConfig(t *testing.T) {
	t.Parallel()
	def, errs := Parse(oneNodeDef(t, map[string]any{
		"id": "code_1", "type": "code",
		"config": map[string]any{"input": "{{ s.q }}", "code": "return { v: input }; // {{ literal }}"},
	}))
	if len(errs) != 0 {
		t.Fatalf("Parse() errors = %+v", errs)
	}
	cfg := def.Nodes[0].Config.(*CodeConfig)
	if cfg.Input != "{{ s.q }}" || cfg.Code != "return { v: input }; // {{ literal }}" {
		t.Errorf("config = %+v", cfg)
	}
}

func TestParseCodeConfigErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		config  map[string]any
		pathSub string
	}{
		{name: "missing input", config: map[string]any{"code": "return 1;"}, pathSub: "config.input"},
		{name: "null input", config: map[string]any{"input": nil, "code": "return 1;"}, pathSub: "config.input"},
		{name: "input wrong type", config: map[string]any{"input": 5, "code": "return 1;"}, pathSub: "config.input"},
		{name: "input too long", config: map[string]any{"input": strings.Repeat("a", 2001), "code": "return 1;"}, pathSub: "config.input"},
		{name: "missing code", config: map[string]any{"input": "x"}, pathSub: "config.code"},
		{name: "null code", config: map[string]any{"input": "x", "code": nil}, pathSub: "config.code"},
		{name: "code wrong type", config: map[string]any{"input": "x", "code": 5}, pathSub: "config.code"},
		{name: "empty code", config: map[string]any{"input": "x", "code": ""}, pathSub: "config.code"},
		{name: "whitespace code", config: map[string]any{"input": "x", "code": "  \n\t "}, pathSub: "config.code"},
		{name: "code too long", config: map[string]any{"input": "x", "code": strings.Repeat("a", 4001)}, pathSub: "config.code"},
		{name: "unknown config field", config: map[string]any{"input": "x", "code": "return 1;", "extra": 1}, pathSub: "config.extra"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, errs := Parse(oneNodeDef(t, map[string]any{"id": "code_1", "type": "code", "config": tt.config}))
			if !hasErr(errs, CodeInvalidConfig, tt.pathSub, "") {
				t.Errorf("Parse() errors = %+v, want INVALID_CONFIG path containing %q", errs, tt.pathSub)
			}
		})
	}

	// retry is not supported for code.
	_, errs := Parse(oneNodeDef(t, map[string]any{
		"id": "code_1", "type": "code", "retry": map[string]any{"maxAttempts": 2},
		"config": map[string]any{"input": "x", "code": "return 1;"},
	}))
	if !hasErr(errs, CodeInvalidConfig, "retry", "") {
		t.Errorf("Parse(retry) errors = %+v, want INVALID_CONFIG on retry", errs)
	}
}
