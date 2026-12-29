package validator

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
)

func strPtr(s string) *string { return &s }

func startNode(id string) map[string]any {
	return map[string]any{
		"id":   id,
		"type": "start",
		"config": map[string]any{
			"inputs": []any{map[string]any{"name": "question", "type": "string", "required": true}},
		},
	}
}

func endNode(id, value string) map[string]any {
	return map[string]any{
		"id":   id,
		"type": "end",
		"config": map[string]any{
			"outputs": []any{map[string]any{"name": "result", "value": value}},
		},
	}
}

func llmNode(id string, modelID int64, prompt string) map[string]any {
	return map[string]any{
		"id":   id,
		"type": "llm",
		"config": map[string]any{
			"modelConfigId": modelID,
			"userPrompt":    prompt,
		},
	}
}

func condNode(id string, expr any) map[string]any {
	return map[string]any{
		"id":     id,
		"type":   "condition",
		"config": map[string]any{"expression": expr},
	}
}

func httpNode(id, url string) map[string]any {
	return map[string]any{
		"id":     id,
		"type":   "http",
		"config": map[string]any{"method": "GET", "url": url},
	}
}

func agentNode(id string, modelID int64, prompt string, tools ...any) map[string]any {
	if tools == nil {
		tools = []any{}
	}
	return map[string]any{
		"id":   id,
		"type": "agent",
		"config": map[string]any{
			"modelConfigId": modelID,
			"userPrompt":    prompt,
			"tools":         tools,
		},
	}
}

func codeNodeDef(id, input, code string) map[string]any {
	return map[string]any{"id": id, "type": "code", "config": map[string]any{"input": input, "code": code}}
}

func humanApprovalNode(id, title, description string) map[string]any {
	cfg := map[string]any{"title": title}
	if description != "" {
		cfg["description"] = description
	}
	return map[string]any{"id": id, "type": "human_approval", "config": cfg}
}

func jsonParseNode(id, input, path string) map[string]any {
	cfg := map[string]any{"input": input}
	if path != "" {
		cfg["path"] = path
	}
	return map[string]any{"id": id, "type": "json_parse", "config": cfg}
}

func kbNode(id string, kbID int64, query string) map[string]any {
	return map[string]any{
		"id":     id,
		"type":   "knowledge",
		"config": map[string]any{"knowledgeBaseId": kbID, "query": query},
	}
}

func edge(id, source, sourceHandle, target string) map[string]any {
	return map[string]any{
		"id":           id,
		"source":       source,
		"sourceHandle": sourceHandle,
		"target":       target,
		"targetHandle": "in",
	}
}

func defJSON(t *testing.T, nodes, edges []any) []byte {
	t.Helper()
	if nodes == nil {
		nodes = []any{}
	}
	if edges == nil {
		edges = []any{}
	}
	b, err := json.Marshal(map[string]any{"schemaVersion": 1, "nodes": nodes, "edges": edges})
	if err != nil {
		t.Fatalf("marshal definition: %v", err)
	}
	return b
}

func validateNodes(t *testing.T, nodes, edges []any, ctx ValidateContext) []definition.ValidationError {
	t.Helper()
	_, errs := ValidateJSON(defJSON(t, nodes, edges), ctx)
	return errs
}

func hasCode(errs []definition.ValidationError, code string) bool {
	return countCode(errs, code) > 0
}

func countCode(errs []definition.ValidationError, code string) int {
	n := 0
	for _, e := range errs {
		if e.Code == code {
			n++
		}
	}
	return n
}

func findCodeFor(errs []definition.ValidationError, code, nodeID string) *definition.ValidationError {
	for i := range errs {
		e := &errs[i]
		if e.Code != code {
			continue
		}
		if nodeID == "" && e.NodeID == nil {
			return e
		}
		if e.NodeID != nil && *e.NodeID == nodeID {
			return e
		}
	}
	return nil
}

func hasCodeWithPath(errs []definition.ValidationError, code, pathSub, msgSub string) bool {
	for _, e := range errs {
		if e.Code != code {
			continue
		}
		if pathSub != "" && !strings.Contains(e.Path, pathSub) {
			continue
		}
		if msgSub != "" && !strings.Contains(e.Message, msgSub) {
			continue
		}
		return true
	}
	return false
}

func leafExpr(op, left string, right *string) map[string]any {
	m := map[string]any{"type": "condition", "operator": op, "left": left}
	if right != nil {
		m["right"] = *right
	}
	return m
}

func groupExpr(logic string, children ...any) map[string]any {
	return map[string]any{"type": "group", "logic": logic, "conditions": children}
}

var chatCtx = ValidateContext{ChatModelConfigIDs: map[int64]struct{}{1: {}}}

func TestValidMinimalWorkflow(t *testing.T) {
	t.Parallel()
	nodes := []any{startNode("start_1"), endNode("end_1", "{{ start_1.question }}")}
	edges := []any{edge("e1", "start_1", "out", "end_1")}
	errs := validateNodes(t, nodes, edges, ValidateContext{})
	if len(errs) != 0 {
		t.Fatalf("valid workflow errors = %+v", errs)
	}
}

func TestValidComplexWorkflow(t *testing.T) {
	t.Parallel()
	expr := groupExpr("and", leafExpr("eq", "{{ llm_1.text }}", strPtr("订单")))
	nodes := []any{
		startNode("start_1"),
		kbNode("kb_1", 2, "{{ start_1.question }}"),
		llmNode("llm_1", 1, "资料：{{ kb_1.context }}\n问题：{{ start_1.question }}"),
		condNode("cond_1", expr),
		httpNode("http_1", "https://api.example.com/orders/{{ start_1.question }}"),
		endNode("end_true", "{{ http_1.body.message }}"),
		llmNode("llm_2", 1, "{{ start_1.question }}"),
		endNode("end_false", "{{ llm_2.text }}"),
	}
	edges := []any{
		edge("e1", "start_1", "out", "kb_1"),
		edge("e2", "kb_1", "out", "llm_1"),
		edge("e3", "llm_1", "out", "cond_1"),
		edge("e4", "cond_1", "true", "http_1"),
		edge("e5", "http_1", "out", "end_true"),
		edge("e6", "cond_1", "false", "llm_2"),
		edge("e7", "llm_2", "out", "end_false"),
	}
	ctx := ValidateContext{
		ChatModelConfigIDs: map[int64]struct{}{1: {}},
		KnowledgeBaseIDs:   map[int64]struct{}{2: {}},
	}
	errs := validateNodes(t, nodes, edges, ctx)
	if len(errs) != 0 {
		t.Fatalf("valid complex workflow errors = %+v", errs)
	}
}

func TestValidRunReferencesAndHTTPTemplates(t *testing.T) {
	t.Parallel()
	end := map[string]any{
		"id":   "end_1",
		"type": "end",
		"config": map[string]any{"outputs": []any{
			map[string]any{"name": "result", "value": "{{ start_1.question }}"},
			map[string]any{"name": "runId", "value": "{{ run.id }}"},
			map[string]any{"name": "meta", "value": "{{ run.mode }}-{{ run.triggerSource }}"},
		}},
	}
	httpNode := map[string]any{
		"id":   "http_1",
		"type": "http",
		"config": map[string]any{
			"method": "POST",
			"url":    "https://api.example.com/x",
			"headers": []any{
				map[string]any{"key": "X-Trace", "value": "{{ run.id }}"},
			},
			"bodyType": "json",
			"body":     map[string]any{"q": "{{ start_1.question }}", "n": 1},
		},
	}
	nodes := []any{startNode("start_1"), httpNode, end, endNode("end_2", "{{ http_1.body }}")}
	edges := []any{
		edge("e1", "start_1", "out", "http_1"),
		edge("e2", "http_1", "out", "end_1"),
		edge("e3", "http_1", "out", "end_2"),
	}
	errs := validateNodes(t, nodes, edges, ValidateContext{})
	if len(errs) != 0 {
		t.Fatalf("valid workflow errors = %+v", errs)
	}
}

func TestValidationSchemaAndSize(t *testing.T) {
	t.Parallel()
	t.Run("invalid json", func(t *testing.T) {
		_, errs := ValidateJSON([]byte("{bad"), ValidateContext{})
		if len(errs) != 1 || errs[0].Code != definition.CodeSchemaInvalid {
			t.Errorf("errs = %+v, want single SCHEMA_INVALID", errs)
		}
	})
	t.Run("unknown top level field", func(t *testing.T) {
		raw := []byte(`{"schemaVersion":1,"nodes":[],"edges":[],"extra":true}`)
		_, errs := ValidateJSON(raw, ValidateContext{})
		if !hasCodeWithPath(errs, definition.CodeSchemaInvalid, "extra", "") {
			t.Errorf("errs = %+v, want SCHEMA_INVALID for extra", errs)
		}
	})
	t.Run("size exceeded", func(t *testing.T) {
		base := defJSON(t, []any{startNode("start_1"), endNode("end_1", "{{ start_1.question }}")}, []any{edge("e1", "start_1", "out", "end_1")})
		raw := append(base, []byte(strings.Repeat(" ", definition.MaxDefinitionBytes))...)
		_, errs := ValidateJSON(raw, ValidateContext{})
		if !hasCode(errs, definition.CodeSizeExceeded) {
			t.Errorf("errs = %+v, want SIZE_EXCEEDED", errs)
		}
	})
}

func TestValidationNodeAndEdgeCodes(t *testing.T) {
	t.Parallel()
	baseEdges := func() []any { return []any{edge("e1", "start_1", "out", "end_1")} }

	t.Run("invalid node id run", func(t *testing.T) {
		nodes := []any{startNode("run"), endNode("end_1", "{{ run.question }}")}
		edges := []any{edge("e1", "run", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeInvalidNodeID, "run"); e == nil || !strings.Contains(e.Path, "nodes[0].id") {
			t.Errorf("errs = %+v, want INVALID_NODE_ID for run", errs)
		}
	})
	t.Run("invalid node id formats", func(t *testing.T) {
		for _, id := range []string{"sys", "1start", "bad-id", strings.Repeat("a", 33)} {
			nodes := []any{startNode(id), endNode("end_1", "{{ "+id+".question }}")}
			edges := []any{edge("e1", id, "out", "end_1")}
			errs := validateNodes(t, nodes, edges, ValidateContext{})
			if e := findCodeFor(errs, definition.CodeInvalidNodeID, id); e == nil {
				t.Errorf("id %q: errs = %+v, want INVALID_NODE_ID", id, errs)
			}
		}
	})
	t.Run("duplicate node id", func(t *testing.T) {
		nodes := []any{startNode("start_1"), startNode("start_1"), endNode("end_1", "{{ start_1.question }}")}
		errs := validateNodes(t, nodes, baseEdges(), ValidateContext{})
		if e := findCodeFor(errs, definition.CodeDuplicateNodeID, "start_1"); e == nil {
			t.Errorf("errs = %+v, want DUPLICATE_NODE_ID", errs)
		}
	})
	t.Run("unknown node types", func(t *testing.T) {
		for _, typ := range []string{"foo", "unknown_type"} {
			nodes := []any{
				startNode("start_1"),
				map[string]any{"id": "x", "type": typ, "config": map[string]any{}},
				endNode("end_1", "{{ start_1.question }}"),
			}
			edges := []any{
				edge("e1", "start_1", "out", "x"),
				edge("e2", "x", "out", "end_1"),
			}
			errs := validateNodes(t, nodes, edges, ValidateContext{})
			if e := findCodeFor(errs, definition.CodeUnknownNodeType, "x"); e == nil || !strings.Contains(e.Message, typ) {
				t.Errorf("type %q: errs = %+v, want UNKNOWN_NODE_TYPE", typ, errs)
			}
		}
	})
	t.Run("invalid config", func(t *testing.T) {
		badStart := startNode("start_1")
		badStart["config"] = map[string]any{"inputs": []any{}}
		nodes := []any{badStart, endNode("end_1", "{{ start_1.question }}")}
		errs := validateNodes(t, nodes, baseEdges(), ValidateContext{})
		if !hasCode(errs, definition.CodeInvalidConfig) {
			t.Errorf("errs = %+v, want INVALID_CONFIG", errs)
		}
	})
	t.Run("edge endpoint not found", func(t *testing.T) {
		nodes := []any{startNode("start_1"), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{
			edge("e1", "start_1", "out", "end_1"),
			edge("e2", "start_1", "out", "missing"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeEdgeEndpointNotFound, ""); e == nil {
			t.Errorf("errs = %+v, want EDGE_ENDPOINT_NOT_FOUND", errs)
		}
	})
	t.Run("duplicate edge", func(t *testing.T) {
		nodes := []any{startNode("start_1"), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{
			edge("e1", "start_1", "out", "end_1"),
			edge("e2", "start_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if !hasCode(errs, definition.CodeDuplicateEdge) {
			t.Errorf("errs = %+v, want DUPLICATE_EDGE", errs)
		}
	})
	t.Run("self loop", func(t *testing.T) {
		nodes := []any{startNode("start_1"), llmNode("llm_1", 1, "{{ start_1.question }}"), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{
			edge("e1", "start_1", "out", "llm_1"),
			edge("e2", "llm_1", "out", "llm_1"),
			edge("e3", "llm_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, chatCtx)
		if e := findCodeFor(errs, definition.CodeSelfLoop, "llm_1"); e == nil {
			t.Errorf("errs = %+v, want SELF_LOOP", errs)
		}
	})
	t.Run("invalid edge id", func(t *testing.T) {
		for _, id := range []string{"", "bad id", "e/1", strings.Repeat("e", 65)} {
			nodes := []any{startNode("start_1"), endNode("end_1", "{{ start_1.question }}")}
			edges := []any{edge(id, "start_1", "out", "end_1")}
			errs := validateNodes(t, nodes, edges, ValidateContext{})
			if !hasCode(errs, definition.CodeInvalidEdgeID) {
				t.Errorf("edge id %q: errs = %+v, want INVALID_EDGE_ID", id, errs)
			}
		}
	})
	t.Run("duplicate edge id", func(t *testing.T) {
		nodes := []any{startNode("start_1"), llmNode("llm_1", 1, "{{ start_1.question }}"), endNode("end_1", "{{ llm_1.text }}")}
		edges := []any{
			edge("dup", "start_1", "out", "llm_1"),
			edge("dup", "llm_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, chatCtx)
		if !hasCode(errs, definition.CodeDuplicateEdgeID) {
			t.Errorf("errs = %+v, want DUPLICATE_EDGE_ID", errs)
		}
	})
}

func TestValidationStructureCodes(t *testing.T) {
	t.Parallel()
	t.Run("invalid handle non condition", func(t *testing.T) {
		nodes := []any{startNode("start_1"), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{map[string]any{
			"id": "e1", "source": "start_1", "sourceHandle": "true", "target": "end_1", "targetHandle": "in",
		}}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if !hasCodeWithPath(errs, definition.CodeInvalidHandle, "sourceHandle", "") {
			t.Errorf("errs = %+v, want INVALID_HANDLE sourceHandle", errs)
		}

		edges[0] = map[string]any{
			"id": "e1", "source": "start_1", "sourceHandle": "out", "target": "end_1", "targetHandle": "out",
		}
		errs = validateNodes(t, nodes, edges, ValidateContext{})
		if !hasCodeWithPath(errs, definition.CodeInvalidHandle, "targetHandle", "") {
			t.Errorf("errs = %+v, want INVALID_HANDLE targetHandle", errs)
		}
	})

	t.Run("condition handles missing false", func(t *testing.T) {
		expr := groupExpr("and", leafExpr("is_empty", "{{ start_1.question }}", nil))
		nodes := []any{startNode("start_1"), condNode("cond_1", expr), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{
			edge("e1", "start_1", "out", "cond_1"),
			edge("e2", "cond_1", "true", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeInvalidHandle, "cond_1"); e == nil {
			t.Errorf("errs = %+v, want INVALID_HANDLE on cond_1", errs)
		}
	})

	t.Run("condition handle duplicated", func(t *testing.T) {
		expr := groupExpr("and", leafExpr("is_empty", "{{ start_1.question }}", nil))
		nodes := []any{
			startNode("start_1"), condNode("cond_1", expr),
			endNode("end_1", "{{ start_1.question }}"),
			endNode("end_2", "{{ start_1.question }}"),
			endNode("end_3", "{{ start_1.question }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "cond_1"),
			edge("e2", "cond_1", "true", "end_1"),
			edge("e3", "cond_1", "true", "end_2"),
			edge("e4", "cond_1", "false", "end_3"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeInvalidHandle, "cond_1"); e == nil {
			t.Errorf("errs = %+v, want INVALID_HANDLE on cond_1", errs)
		}
	})

	t.Run("condition handle invalid value", func(t *testing.T) {
		expr := groupExpr("and", leafExpr("is_empty", "{{ start_1.question }}", nil))
		nodes := []any{startNode("start_1"), condNode("cond_1", expr), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{
			edge("e1", "start_1", "out", "cond_1"),
			edge("e2", "cond_1", "maybe", "end_1"),
			edge("e3", "cond_1", "false", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if !hasCodeWithPath(errs, definition.CodeInvalidHandle, "sourceHandle", "") {
			t.Errorf("errs = %+v, want INVALID_HANDLE for maybe", errs)
		}
	})

	t.Run("missing start", func(t *testing.T) {
		nodes := []any{endNode("end_1", "{{ start_1.question }}")}
		errs := validateNodes(t, nodes, nil, ValidateContext{})
		if !hasCode(errs, definition.CodeMissingStart) {
			t.Errorf("errs = %+v, want MISSING_START", errs)
		}
	})
	t.Run("multiple start", func(t *testing.T) {
		nodes := []any{startNode("start_1"), startNode("start_2"), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{
			edge("e1", "start_1", "out", "end_1"),
			edge("e2", "start_2", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if !hasCode(errs, definition.CodeMultipleStart) {
			t.Errorf("errs = %+v, want MULTIPLE_START", errs)
		}
	})
	t.Run("missing end", func(t *testing.T) {
		nodes := []any{startNode("start_1")}
		errs := validateNodes(t, nodes, nil, ValidateContext{})
		if !hasCode(errs, definition.CodeMissingEnd) {
			t.Errorf("errs = %+v, want MISSING_END", errs)
		}
	})
	t.Run("too many end", func(t *testing.T) {
		nodes := []any{startNode("start_1")}
		edges := make([]any, 0, 11)
		for i := 1; i <= 11; i++ {
			id := "end_" + string(rune('a'+i-1))
			nodes = append(nodes, endNode(id, "{{ start_1.question }}"))
			edges = append(edges, edge("e"+string(rune('a'+i-1)), "start_1", "out", id))
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if !hasCode(errs, definition.CodeTooManyEnd) {
			t.Errorf("errs = %+v, want TOO_MANY_END", errs)
		}
	})
	t.Run("invalid start edge", func(t *testing.T) {
		nodes := []any{startNode("start_1"), llmNode("llm_1", 1, "{{ start_1.question }}"), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{
			edge("e1", "start_1", "out", "llm_1"),
			edge("e2", "llm_1", "out", "end_1"),
			edge("e3", "llm_1", "out", "start_1"),
		}
		errs := validateNodes(t, nodes, edges, chatCtx)
		if !hasCode(errs, definition.CodeInvalidStartEdge) {
			t.Errorf("errs = %+v, want INVALID_START_EDGE", errs)
		}
	})
	t.Run("invalid end edge", func(t *testing.T) {
		nodes := []any{startNode("start_1"), endNode("end_1", "{{ start_1.question }}"), endNode("end_2", "{{ start_1.question }}")}
		edges := []any{
			edge("e1", "start_1", "out", "end_1"),
			edge("e2", "start_1", "out", "end_2"),
			edge("e3", "end_1", "out", "end_2"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if !hasCode(errs, definition.CodeInvalidEndEdge) {
			t.Errorf("errs = %+v, want INVALID_END_EDGE", errs)
		}
	})
	t.Run("missing incoming", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			llmNode("llm_1", 1, "{{ start_1.question }}"),
			llmNode("llm_2", 1, "{{ start_1.question }}"),
			endNode("end_1", "{{ start_1.question }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "llm_1"),
			edge("e2", "llm_1", "out", "end_1"),
			edge("e3", "llm_2", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, chatCtx)
		if e := findCodeFor(errs, definition.CodeMissingIncoming, "llm_2"); e == nil {
			t.Errorf("errs = %+v, want MISSING_INCOMING for llm_2", errs)
		}
	})
	t.Run("missing outgoing", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			llmNode("llm_1", 1, "{{ start_1.question }}"),
			llmNode("llm_2", 1, "{{ start_1.question }}"),
			endNode("end_1", "{{ start_1.question }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "llm_1"),
			edge("e2", "llm_1", "out", "end_1"),
			edge("e3", "start_1", "out", "llm_2"),
		}
		errs := validateNodes(t, nodes, edges, chatCtx)
		if e := findCodeFor(errs, definition.CodeMissingOutgoing, "llm_2"); e == nil {
			t.Errorf("errs = %+v, want MISSING_OUTGOING for llm_2", errs)
		}
	})
}

func TestValidationGraphCodes(t *testing.T) {
	t.Parallel()
	t.Run("graph cycle", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			llmNode("a", 1, "{{ start_1.question }}"),
			llmNode("b", 1, "{{ a.text }}"),
			endNode("end_1", "{{ start_1.question }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "a"),
			edge("e2", "a", "out", "b"),
			edge("e3", "b", "out", "a"),
			edge("e4", "b", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{ChatModelConfigIDs: map[int64]struct{}{1: {}}})
		e := findCodeFor(errs, definition.CodeGraphCycle, "a")
		if e == nil {
			t.Fatalf("errs = %+v, want GRAPH_CYCLE on a", errs)
		}
		if !strings.Contains(e.Message, "a → b → a") {
			t.Errorf("cycle message = %q, want path a → b → a", e.Message)
		}
		if !strings.Contains(e.Path, "nodes[1]") {
			t.Errorf("cycle path = %q, want nodes[1]", e.Path)
		}
	})
	t.Run("unreachable node", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			httpNode("x", "https://example.com"),
			endNode("end_1", "{{ start_1.question }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "end_1"),
			edge("e2", "x", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeUnreachableNode, "x"); e == nil {
			t.Errorf("errs = %+v, want UNREACHABLE_NODE for x", errs)
		}
	})
	t.Run("cannot reach end", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			llmNode("a", 1, "{{ start_1.question }}"),
			llmNode("b", 1, "{{ a.text }}"),
			endNode("end_1", "{{ start_1.question }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "a"),
			edge("e2", "a", "out", "b"),
			edge("e3", "b", "out", "a"),
			edge("e4", "start_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{ChatModelConfigIDs: map[int64]struct{}{1: {}}})
		if e := findCodeFor(errs, definition.CodeCannotReachEnd, "a"); e == nil {
			t.Errorf("errs = %+v, want CANNOT_REACH_END for a", errs)
		}
		if e := findCodeFor(errs, definition.CodeCannotReachEnd, "b"); e == nil {
			t.Errorf("errs = %+v, want CANNOT_REACH_END for b", errs)
		}
	})
}

func TestValidationEndDominanceRule(t *testing.T) {
	t.Parallel()
	expr := groupExpr("and", leafExpr("is_empty", "{{ start_1.question }}", nil))

	t.Run("branch end may reference nodes dominating it", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			condNode("cond_1", expr),
			httpNode("http_1", "https://example.com/a"),
			llmNode("llm_1", 1, "{{ start_1.question }}"),
			endNode("end_true", "{{ http_1.body.message }}"),
			endNode("end_false", "{{ llm_1.text }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "cond_1"),
			edge("e2", "cond_1", "true", "http_1"),
			edge("e3", "cond_1", "false", "llm_1"),
			edge("e4", "http_1", "out", "end_true"),
			edge("e5", "llm_1", "out", "end_false"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{ChatModelConfigIDs: map[int64]struct{}{1: {}}})
		if len(errs) != 0 {
			t.Errorf("errs = %+v, want none", errs)
		}
	})

	t.Run("merge end cannot reference a branch node", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			condNode("cond_1", expr),
			httpNode("http_1", "https://example.com/a"),
			llmNode("llm_1", 1, "{{ start_1.question }}"),
			endNode("end_1", "{{ http_1.body.message }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "cond_1"),
			edge("e2", "cond_1", "true", "http_1"),
			edge("e3", "cond_1", "false", "llm_1"),
			edge("e4", "http_1", "out", "end_1"),
			edge("e5", "llm_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{ChatModelConfigIDs: map[int64]struct{}{1: {}}})
		e := findCodeFor(errs, definition.CodeNonAncestorRef, "end_1")
		if e == nil {
			t.Fatalf("errs = %+v, want NON_ANCESTOR_REF on end_1", errs)
		}
		if !strings.Contains(e.Message, "支配") {
			t.Errorf("message = %q, want mention of dominance", e.Message)
		}
	})

	t.Run("merge end may reference start and condition", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			condNode("cond_1", expr),
			httpNode("http_1", "https://example.com/a"),
			llmNode("llm_1", 1, "{{ start_1.question }}"),
			endNode("end_1", "{{ start_1.question }}-{{ cond_1.result }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "cond_1"),
			edge("e2", "cond_1", "true", "http_1"),
			edge("e3", "cond_1", "false", "llm_1"),
			edge("e4", "http_1", "out", "end_1"),
			edge("e5", "llm_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{ChatModelConfigIDs: map[int64]struct{}{1: {}}})
		if len(errs) != 0 {
			t.Errorf("errs = %+v, want none", errs)
		}
	})
}

func TestValidationTemplateAndReferenceCodes(t *testing.T) {
	t.Parallel()
	simple := func(endValue string, ctx ValidateContext) []definition.ValidationError {
		return validateNodes(t,
			[]any{startNode("start_1"), endNode("end_1", endValue)},
			[]any{edge("e1", "start_1", "out", "end_1")}, ctx)
	}

	t.Run("template syntax in end output", func(t *testing.T) {
		errs := simple("{{ start_1.question", ValidateContext{})
		if e := findCodeFor(errs, definition.CodeTemplateSyntax, "end_1"); e == nil || !strings.Contains(e.Path, "nodes[1].config.outputs[0].value") {
			t.Errorf("errs = %+v, want TEMPLATE_SYNTAX with path", errs)
		}
	})
	t.Run("template syntax in llm prompt", func(t *testing.T) {
		nodes := []any{startNode("start_1"), llmNode("llm_1", 1, "{{ start_1.question }} {{ bad"), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{edge("e1", "start_1", "out", "llm_1"), edge("e2", "llm_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, chatCtx)
		if e := findCodeFor(errs, definition.CodeTemplateSyntax, "llm_1"); e == nil || !strings.Contains(e.Path, "userPrompt") {
			t.Errorf("errs = %+v, want TEMPLATE_SYNTAX on llm_1.userPrompt", errs)
		}
	})
	t.Run("template syntax in http fields and json body", func(t *testing.T) {
		h := map[string]any{
			"id":   "http_1",
			"type": "http",
			"config": map[string]any{
				"method": "POST",
				"url":    "https://example.com/{{ start_1.question }}",
				"headers": []any{
					map[string]any{"key": "X-A", "value": "{{ broken"},
				},
				"query": []any{
					map[string]any{"key": "q", "value": "{{ broken2"},
				},
				"bodyType": "json",
				"body":     map[string]any{"nested": []any{"{{ broken3"}},
			},
		}
		nodes := []any{startNode("start_1"), h, endNode("end_1", "{{ start_1.question }}")}
		edges := []any{edge("e1", "start_1", "out", "http_1"), edge("e2", "http_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if countCode(errs, definition.CodeTemplateSyntax) != 3 {
			t.Errorf("errs = %+v, want 3 TEMPLATE_SYNTAX errors", errs)
		}
		if !hasCodeWithPath(errs, definition.CodeTemplateSyntax, "headers[0].value", "") ||
			!hasCodeWithPath(errs, definition.CodeTemplateSyntax, "query[0].value", "") ||
			!hasCodeWithPath(errs, definition.CodeTemplateSyntax, "body.nested[0]", "") {
			t.Errorf("errs = %+v, want paths for header/query/body", errs)
		}
	})
	t.Run("template syntax in knowledge query", func(t *testing.T) {
		nodes := []any{startNode("start_1"), kbNode("kb_1", 2, "{{ broken"), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{edge("e1", "start_1", "out", "kb_1"), edge("e2", "kb_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ValidateContext{KnowledgeBaseIDs: map[int64]struct{}{2: {}}})
		if e := findCodeFor(errs, definition.CodeTemplateSyntax, "kb_1"); e == nil || !strings.Contains(e.Path, "query") {
			t.Errorf("errs = %+v, want TEMPLATE_SYNTAX on kb_1.query", errs)
		}
	})
	t.Run("template syntax in condition", func(t *testing.T) {
		expr := groupExpr("and", leafExpr("is_empty", "{{ broken", nil))
		nodes := []any{
			startNode("start_1"), condNode("cond_1", expr),
			endNode("end_1", "{{ start_1.question }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "cond_1"),
			edge("e2", "cond_1", "true", "end_1"),
			edge("e3", "cond_1", "false", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeTemplateSyntax, "cond_1"); e == nil || !strings.Contains(e.Path, "expression.conditions[0].left") {
			t.Errorf("errs = %+v, want TEMPLATE_SYNTAX on condition left", errs)
		}
	})
	t.Run("non ancestor self reference", func(t *testing.T) {
		nodes := []any{startNode("start_1"), llmNode("llm_1", 1, "{{ llm_1.text }}"), endNode("end_1", "{{ llm_1.text }}")}
		edges := []any{edge("e1", "start_1", "out", "llm_1"), edge("e2", "llm_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, chatCtx)
		if e := findCodeFor(errs, definition.CodeNonAncestorRef, "llm_1"); e == nil {
			t.Errorf("errs = %+v, want NON_ANCESTOR_REF on llm_1", errs)
		}
	})
	t.Run("non ancestor sibling reference", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			llmNode("a", 1, "{{ start_1.question }}"),
			llmNode("b", 1, "{{ start_1.question }}"),
			endNode("end_1", "{{ a.text }}"),
			endNode("end_2", "{{ b.text }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "a"),
			edge("e2", "start_1", "out", "b"),
			edge("e3", "a", "out", "end_1"),
			edge("e4", "b", "out", "end_2"),
		}
		errs := validateNodes(t, nodes, edges, chatCtx)
		// Swap end outputs so each end references the other branch.
		nodes[3] = endNode("end_1", "{{ b.text }}")
		nodes[4] = endNode("end_2", "{{ a.text }}")
		errs = validateNodes(t, nodes, edges, chatCtx)
		if countCode(errs, definition.CodeNonAncestorRef) != 2 {
			t.Errorf("errs = %+v, want 2 NON_ANCESTOR_REF", errs)
		}
	})
	t.Run("invalid variable refs", func(t *testing.T) {
		tests := []struct {
			name  string
			value string
			msg   string
		}{
			{name: "unknown root", value: "{{ missing.x }}", msg: "missing"},
			{name: "run unknown field", value: "{{ run.foo }}", msg: "foo"},
			{name: "run without field", value: "{{ run }}", msg: "run"},
			{name: "run index", value: "{{ run[0] }}", msg: "下标"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				errs := simple(tt.value, ValidateContext{})
				e := findCodeFor(errs, definition.CodeInvalidVariableRef, "end_1")
				if e == nil || !strings.Contains(e.Message, tt.msg) {
					t.Errorf("errs = %+v, want INVALID_VARIABLE_REF mentioning %q", errs, tt.msg)
				}
			})
		}
	})
	t.Run("invalid condition expression", func(t *testing.T) {
		expr := leafExpr("eq", "{{ start_1.question }}", strPtr("x"))
		nodes := []any{
			startNode("start_1"), condNode("cond_1", expr),
			endNode("end_1", "{{ start_1.question }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "cond_1"),
			edge("e2", "cond_1", "true", "end_1"),
			edge("e3", "cond_1", "false", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeInvalidCondition, "cond_1"); e == nil || !strings.Contains(e.Path, "expression") {
			t.Errorf("errs = %+v, want INVALID_CONDITION on cond_1", errs)
		}
	})
	t.Run("condition reference invalid variable", func(t *testing.T) {
		expr := groupExpr("and", leafExpr("is_empty", "{{ missing.x }}", nil))
		nodes := []any{
			startNode("start_1"), condNode("cond_1", expr),
			endNode("end_1", "{{ start_1.question }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "cond_1"),
			edge("e2", "cond_1", "true", "end_1"),
			edge("e3", "cond_1", "false", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeInvalidVariableRef, "cond_1"); e == nil || !strings.Contains(e.Path, "expression") {
			t.Errorf("errs = %+v, want INVALID_VARIABLE_REF in condition", errs)
		}
	})
}

func TestValidationResourceCodes(t *testing.T) {
	t.Parallel()
	t.Run("model config not found", func(t *testing.T) {
		nodes := []any{startNode("start_1"), llmNode("llm_1", 99, "{{ start_1.question }}"), endNode("end_1", "{{ llm_1.text }}")}
		edges := []any{edge("e1", "start_1", "out", "llm_1"), edge("e2", "llm_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, chatCtx)
		if e := findCodeFor(errs, definition.CodeModelConfigNotFound, "llm_1"); e == nil || !strings.Contains(e.Path, "modelConfigId") {
			t.Errorf("errs = %+v, want MODEL_CONFIG_NOT_FOUND", errs)
		}
		okErrs := validateNodes(t, nodes, edges, ValidateContext{ChatModelConfigIDs: map[int64]struct{}{99: {}}})
		if len(okErrs) != 0 {
			t.Errorf("with model config 99 present: errs = %+v, want none", okErrs)
		}
	})
	t.Run("knowledge base not found", func(t *testing.T) {
		nodes := []any{startNode("start_1"), kbNode("kb_1", 5, "{{ start_1.question }}"), endNode("end_1", "{{ kb_1.context }}")}
		edges := []any{edge("e1", "start_1", "out", "kb_1"), edge("e2", "kb_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeKnowledgeBaseNotFound, "kb_1"); e == nil || !strings.Contains(e.Path, "knowledgeBaseId") {
			t.Errorf("errs = %+v, want KNOWLEDGE_BASE_NOT_FOUND", errs)
		}
		okErrs := validateNodes(t, nodes, edges, ValidateContext{KnowledgeBaseIDs: map[int64]struct{}{5: {}}})
		if len(okErrs) != 0 {
			t.Errorf("with knowledge base 5 present: errs = %+v, want none", okErrs)
		}
	})
}

func TestValidationErrorCap(t *testing.T) {
	t.Parallel()
	// Build a workflow with many independent errors.
	nodes := []any{startNode("start_1")}
	edges := []any{}
	for i := 0; i < 60; i++ {
		id := "x" + string(rune('A'+i%26)) + string(rune('a'+i/26))
		node := llmNode(id, 99, "{{ start_1.question }}")
		nodes = append(nodes, node)
		edges = append(edges, edge("e"+id, "start_1", "out", id))
	}
	errs := validateNodes(t, nodes, edges, ValidateContext{})
	if len(errs) > definition.MaxValidationErrors {
		t.Errorf("len(errs) = %d, want <= %d", len(errs), definition.MaxValidationErrors)
	}
	if len(errs) == 0 {
		t.Error("expected validation errors")
	}
}

func TestValidationAllowsEndReferencingConditionFreeNodesOnly(t *testing.T) {
	t.Parallel()
	// A condition node directly feeding an end and referenced by it is safe
	// (the condition itself has no condition ancestor).
	expr := groupExpr("and", leafExpr("is_empty", "{{ start_1.question }}", nil))
	nodes := []any{
		startNode("start_1"), condNode("cond_1", expr),
		endNode("end_1", "{{ cond_1.result }}"),
		endNode("end_2", "{{ start_1.question }}"),
	}
	edges := []any{
		edge("e1", "start_1", "out", "cond_1"),
		edge("e2", "cond_1", "true", "end_1"),
		edge("e3", "cond_1", "false", "end_2"),
	}
	errs := validateNodes(t, nodes, edges, ValidateContext{})
	if len(errs) != 0 {
		t.Errorf("errs = %+v, want none", errs)
	}
}

func TestValidationErrorsAreJSONSerializable(t *testing.T) {
	t.Parallel()
	errs := validateNodes(t,
		[]any{startNode("start_1"), endNode("end_1", "{{ missing.x }}")},
		[]any{edge("e1", "start_1", "out", "end_1")}, ValidateContext{})
	if len(errs) == 0 {
		t.Fatal("expected errors")
	}
	raw, err := json.Marshal(errs[0])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, field := range []string{"code", "nodeId", "edgeId", "path", "message"} {
		if _, ok := obj[field]; !ok {
			t.Errorf("error JSON missing %q: %s", field, raw)
		}
	}
}

func TestValidationAgentNode(t *testing.T) {
	t.Parallel()
	kbTool := map[string]any{
		"type": "knowledge", "name": "search_policy", "description": "检索政策",
		"knowledgeBaseId": 2, "topK": 3, "scoreThreshold": 0.2,
	}
	httpTool := map[string]any{
		"type": "http", "name": "query_order", "description": "查询订单",
		"method": "POST", "url": "https://api.example.com/orders/{{ start_1.question }}",
		"headers":  []any{map[string]any{"key": "X-Trace", "value": "{{ run.id }}"}},
		"query":    []any{map[string]any{"key": "q", "value": "{{ start_1.question }}"}},
		"bodyType": "json",
		"body":     map[string]any{"q": "{{ start_1.question }}", "n": 1},
	}
	ctx := ValidateContext{
		ChatModelConfigIDs: map[int64]struct{}{1: {}},
		KnowledgeBaseIDs:   map[int64]struct{}{2: {}},
	}

	t.Run("valid agent with tools and templates", func(t *testing.T) {
		agent := agentNode("agent_1", 1, "{{ start_1.question }}", kbTool, httpTool)
		agent["config"].(map[string]any)["systemPrompt"] = "你是助手 {{ start_1.question }}"
		nodes := []any{startNode("start_1"), agent, endNode("end_1", "{{ agent_1.text }}")}
		edges := []any{edge("e1", "start_1", "out", "agent_1"), edge("e2", "agent_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ctx)
		if len(errs) != 0 {
			t.Errorf("errs = %+v, want none", errs)
		}
	})

	t.Run("model config not found", func(t *testing.T) {
		nodes := []any{startNode("start_1"), agentNode("agent_1", 99, "{{ start_1.question }}"), endNode("end_1", "{{ agent_1.text }}")}
		edges := []any{edge("e1", "start_1", "out", "agent_1"), edge("e2", "agent_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ctx)
		if e := findCodeFor(errs, definition.CodeModelConfigNotFound, "agent_1"); e == nil || !strings.Contains(e.Path, "modelConfigId") {
			t.Errorf("errs = %+v, want MODEL_CONFIG_NOT_FOUND on agent_1.modelConfigId", errs)
		}
	})

	t.Run("knowledge tool base not found", func(t *testing.T) {
		badTool := map[string]any{"type": "knowledge", "name": "kb", "description": "d", "knowledgeBaseId": 77}
		nodes := []any{startNode("start_1"), agentNode("agent_1", 1, "{{ start_1.question }}", badTool), endNode("end_1", "{{ agent_1.text }}")}
		edges := []any{edge("e1", "start_1", "out", "agent_1"), edge("e2", "agent_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ctx)
		if e := findCodeFor(errs, definition.CodeKnowledgeBaseNotFound, "agent_1"); e == nil || !strings.Contains(e.Path, "tools[0].knowledgeBaseId") {
			t.Errorf("errs = %+v, want KNOWLEDGE_BASE_NOT_FOUND on tools[0].knowledgeBaseId", errs)
		}
	})

	t.Run("template syntax in prompts and http tool", func(t *testing.T) {
		badHTTP := map[string]any{
			"type": "http", "name": "h", "description": "d", "method": "POST",
			"url":      "https://example.com/{{ broken1",
			"headers":  []any{map[string]any{"key": "X-A", "value": "{{ broken2"}},
			"query":    []any{map[string]any{"key": "q", "value": "{{ broken3"}},
			"bodyType": "json",
			"body":     map[string]any{"nested": []any{"{{ broken4"}},
		}
		agent := agentNode("agent_1", 1, "{{ broken0", badHTTP)
		agent["config"].(map[string]any)["systemPrompt"] = "{{ broken5"
		nodes := []any{startNode("start_1"), agent, endNode("end_1", "{{ start_1.question }}")}
		edges := []any{edge("e1", "start_1", "out", "agent_1"), edge("e2", "agent_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ctx)
		for _, path := range []string{"systemPrompt", "userPrompt", "tools[0].url", "tools[0].headers[0].value", "tools[0].query[0].value", "tools[0].body.nested[0]"} {
			if !hasCodeWithPath(errs, definition.CodeTemplateSyntax, path, "") {
				t.Errorf("errs = %+v, want TEMPLATE_SYNTAX at %s", errs, path)
			}
		}
	})

	t.Run("non ancestor refs in prompts and http tool", func(t *testing.T) {
		agent := agentNode("agent_1", 1, "{{ llm_1.text }}", map[string]any{
			"type": "http", "name": "h", "description": "d", "method": "GET",
			"url": "https://example.com/{{ llm_1.text }}",
		})
		nodes := []any{
			startNode("start_1"),
			llmNode("llm_1", 1, "{{ start_1.question }}"),
			agent,
			endNode("end_1", "{{ start_1.question }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "llm_1"),
			edge("e2", "llm_1", "out", "end_1"),
			edge("e3", "start_1", "out", "agent_1"),
			edge("e4", "agent_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ctx)
		if countCode(errs, definition.CodeNonAncestorRef) != 2 {
			t.Errorf("errs = %+v, want 2 NON_ANCESTOR_REF", errs)
		}
	})

	t.Run("agent source handle must be out", func(t *testing.T) {
		nodes := []any{startNode("start_1"), agentNode("agent_1", 1, "{{ start_1.question }}"), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{edge("e1", "start_1", "out", "agent_1"), map[string]any{
			"id": "e2", "source": "agent_1", "sourceHandle": "true", "target": "end_1", "targetHandle": "in",
		}}
		errs := validateNodes(t, nodes, edges, ctx)
		if e := findCodeFor(errs, definition.CodeInvalidHandle, "agent_1"); e == nil {
			t.Errorf("errs = %+v, want INVALID_HANDLE for agent_1", errs)
		}
	})
}

func TestValidationJSONParseNode(t *testing.T) {
	t.Parallel()

	t.Run("valid workflow with template and path", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			jsonParseNode("json_1", "{{ start_1.question }}", "intent.items[0].name"),
			endNode("end_1", "{{ json_1.value.name }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "json_1"),
			edge("e2", "json_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if len(errs) != 0 {
			t.Errorf("errs = %+v, want none", errs)
		}
	})

	t.Run("template syntax in input", func(t *testing.T) {
		nodes := []any{startNode("start_1"), jsonParseNode("json_1", "{{ start_1.question", ""), endNode("end_1", "{{ json_1.value }}")}
		edges := []any{edge("e1", "start_1", "out", "json_1"), edge("e2", "json_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeTemplateSyntax, "json_1"); e == nil || !strings.Contains(e.Path, "config.input") {
			t.Errorf("errs = %+v, want TEMPLATE_SYNTAX on json_1.config.input", errs)
		}
	})

	t.Run("non ancestor reference in input", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			llmNode("llm_1", 1, "{{ start_1.question }}"),
			jsonParseNode("json_1", "{{ llm_1.text }}", ""),
			endNode("end_1", "{{ json_1.value }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "llm_1"),
			edge("e2", "llm_1", "out", "end_1"),
			edge("e3", "start_1", "out", "json_1"),
			edge("e4", "json_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, chatCtx)
		if e := findCodeFor(errs, definition.CodeNonAncestorRef, "json_1"); e == nil || !strings.Contains(e.Path, "config.input") {
			t.Errorf("errs = %+v, want NON_ANCESTOR_REF on json_1.config.input", errs)
		}
	})

	t.Run("invalid path reports INVALID_CONFIG", func(t *testing.T) {
		nodes := []any{startNode("start_1"), jsonParseNode("json_1", "{{ start_1.question }}", "a..b"), endNode("end_1", "{{ json_1.value }}")}
		edges := []any{edge("e1", "start_1", "out", "json_1"), edge("e2", "json_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if !hasCodeWithPath(errs, definition.CodeInvalidConfig, "config.path", "") {
			t.Errorf("errs = %+v, want INVALID_CONFIG on config.path", errs)
		}
	})

	t.Run("retry is not allowed", func(t *testing.T) {
		n := jsonParseNode("json_1", "{{ start_1.question }}", "")
		n["retry"] = map[string]any{"maxAttempts": 2, "backoffMs": 100}
		nodes := []any{startNode("start_1"), n, endNode("end_1", "{{ json_1.value }}")}
		edges := []any{edge("e1", "start_1", "out", "json_1"), edge("e2", "json_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if !hasCodeWithPath(errs, definition.CodeInvalidConfig, "retry", "") {
			t.Errorf("errs = %+v, want INVALID_CONFIG on retry", errs)
		}
	})

	t.Run("source handle must be out", func(t *testing.T) {
		nodes := []any{startNode("start_1"), jsonParseNode("json_1", "{{ start_1.question }}", ""), endNode("end_1", "{{ json_1.value }}")}
		edges := []any{edge("e1", "start_1", "out", "json_1"), map[string]any{
			"id": "e2", "source": "json_1", "sourceHandle": "true", "target": "end_1", "targetHandle": "in",
		}}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeInvalidHandle, "json_1"); e == nil {
			t.Errorf("errs = %+v, want INVALID_HANDLE for json_1", errs)
		}
	})
}

func TestValidationHumanApprovalNode(t *testing.T) {
	t.Parallel()

	t.Run("valid workflow with templates", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			humanApprovalNode("approval_1", "确认 {{ start_1.question }}", "说明 {{ start_1.question }}"),
			endNode("end_1", "{{ approval_1.approved }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "approval_1"),
			edge("e2", "approval_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if len(errs) != 0 {
			t.Errorf("errs = %+v, want none", errs)
		}
	})

	t.Run("template syntax in title and description", func(t *testing.T) {
		nodes := []any{startNode("start_1"), humanApprovalNode("approval_1", "{{ broken1", "{{ broken2"), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{edge("e1", "start_1", "out", "approval_1"), edge("e2", "approval_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if !hasCodeWithPath(errs, definition.CodeTemplateSyntax, "config.title", "") ||
			!hasCodeWithPath(errs, definition.CodeTemplateSyntax, "config.description", "") {
			t.Errorf("errs = %+v, want TEMPLATE_SYNTAX on title and description", errs)
		}
	})

	t.Run("non ancestor reference in title", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			llmNode("llm_1", 1, "{{ start_1.question }}"),
			humanApprovalNode("approval_1", "{{ llm_1.text }}", ""),
			endNode("end_1", "{{ start_1.question }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "llm_1"),
			edge("e2", "llm_1", "out", "end_1"),
			edge("e3", "start_1", "out", "approval_1"),
			edge("e4", "approval_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, chatCtx)
		if e := findCodeFor(errs, definition.CodeNonAncestorRef, "approval_1"); e == nil || !strings.Contains(e.Path, "config.title") {
			t.Errorf("errs = %+v, want NON_ANCESTOR_REF on approval_1.config.title", errs)
		}
	})

	t.Run("retry is not allowed", func(t *testing.T) {
		n := humanApprovalNode("approval_1", "title", "")
		n["retry"] = map[string]any{"maxAttempts": 2, "backoffMs": 100}
		nodes := []any{startNode("start_1"), n, endNode("end_1", "{{ start_1.question }}")}
		edges := []any{edge("e1", "start_1", "out", "approval_1"), edge("e2", "approval_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if !hasCodeWithPath(errs, definition.CodeInvalidConfig, "retry", "") {
			t.Errorf("errs = %+v, want INVALID_CONFIG on retry", errs)
		}
	})

	t.Run("source handle must be out", func(t *testing.T) {
		nodes := []any{startNode("start_1"), humanApprovalNode("approval_1", "title", ""), endNode("end_1", "{{ start_1.question }}")}
		edges := []any{edge("e1", "start_1", "out", "approval_1"), map[string]any{
			"id": "e2", "source": "approval_1", "sourceHandle": "true", "target": "end_1", "targetHandle": "in",
		}}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeInvalidHandle, "approval_1"); e == nil {
			t.Errorf("errs = %+v, want INVALID_HANDLE for approval_1", errs)
		}
	})
}

func TestValidationCodeNode(t *testing.T) {
	t.Parallel()

	t.Run("valid workflow with template input and literal code", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			codeNodeDef("code_1", "{{ start_1.question }}", "return { literal: '{{ not_a_template }}', q: input };"),
			endNode("end_1", "{{ code_1.value.q }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "code_1"),
			edge("e2", "code_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if len(errs) != 0 {
			t.Errorf("errs = %+v, want none", errs)
		}
	})

	t.Run("template syntax in input", func(t *testing.T) {
		nodes := []any{startNode("start_1"), codeNodeDef("code_1", "{{ start_1.question", "return 1;"), endNode("end_1", "{{ code_1.value }}")}
		edges := []any{edge("e1", "start_1", "out", "code_1"), edge("e2", "code_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeTemplateSyntax, "code_1"); e == nil || !strings.Contains(e.Path, "config.input") {
			t.Errorf("errs = %+v, want TEMPLATE_SYNTAX on code_1.config.input", errs)
		}
	})

	t.Run("non ancestor reference in input", func(t *testing.T) {
		nodes := []any{
			startNode("start_1"),
			llmNode("llm_1", 1, "{{ start_1.question }}"),
			codeNodeDef("code_1", "{{ llm_1.text }}", "return input;"),
			endNode("end_1", "{{ start_1.question }}"),
		}
		edges := []any{
			edge("e1", "start_1", "out", "llm_1"),
			edge("e2", "llm_1", "out", "end_1"),
			edge("e3", "start_1", "out", "code_1"),
			edge("e4", "code_1", "out", "end_1"),
		}
		errs := validateNodes(t, nodes, edges, chatCtx)
		if e := findCodeFor(errs, definition.CodeNonAncestorRef, "code_1"); e == nil || !strings.Contains(e.Path, "config.input") {
			t.Errorf("errs = %+v, want NON_ANCESTOR_REF on code_1.config.input", errs)
		}
	})

	t.Run("retry is not allowed", func(t *testing.T) {
		n := codeNodeDef("code_1", "{{ start_1.question }}", "return input;")
		n["retry"] = map[string]any{"maxAttempts": 2, "backoffMs": 100}
		nodes := []any{startNode("start_1"), n, endNode("end_1", "{{ code_1.value }}")}
		edges := []any{edge("e1", "start_1", "out", "code_1"), edge("e2", "code_1", "out", "end_1")}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if !hasCodeWithPath(errs, definition.CodeInvalidConfig, "retry", "") {
			t.Errorf("errs = %+v, want INVALID_CONFIG on retry", errs)
		}
	})

	t.Run("source handle must be out", func(t *testing.T) {
		nodes := []any{startNode("start_1"), codeNodeDef("code_1", "{{ start_1.question }}", "return input;"), endNode("end_1", "{{ code_1.value }}")}
		edges := []any{edge("e1", "start_1", "out", "code_1"), map[string]any{
			"id": "e2", "source": "code_1", "sourceHandle": "true", "target": "end_1", "targetHandle": "in",
		}}
		errs := validateNodes(t, nodes, edges, ValidateContext{})
		if e := findCodeFor(errs, definition.CodeInvalidHandle, "code_1"); e == nil {
			t.Errorf("errs = %+v, want INVALID_HANDLE for code_1", errs)
		}
	})
}
