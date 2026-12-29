package definition

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var (
	nodeIDPattern        = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,31}$`)
	edgeIDPattern        = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	inputNamePattern     = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,31}$`)
	jsonParsePathPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*|\[\d+\])*$`)
)

var (
	topLevelKeys = keySet("schemaVersion", "nodes", "edges")
	nodeKeys     = keySet("id", "type", "name", "position", "timeoutMs", "retry", "config")
	positionKeys = keySet("x", "y")
	retryKeys    = keySet("maxAttempts", "backoffMs")
	edgeKeys     = keySet("id", "source", "sourceHandle", "target", "targetHandle")

	startConfigKeys         = keySet("inputs")
	startInputKeys          = keySet("name", "type", "required", "default", "description")
	endConfigKeys           = keySet("outputs")
	endOutputKeys           = keySet("name", "value")
	llmConfigKeys           = keySet("modelConfigId", "systemPrompt", "userPrompt", "temperature", "maxTokens")
	conditionConfigKeys     = keySet("expression")
	httpConfigKeys          = keySet("method", "url", "headers", "query", "bodyType", "body", "failOnHttpError")
	httpKVKeys              = keySet("key", "value")
	knowledgeConfigKeys     = keySet("knowledgeBaseId", "query", "topK", "scoreThreshold")
	agentConfigKeys         = keySet("modelConfigId", "systemPrompt", "userPrompt", "temperature", "maxTokens", "maxIterations", "tools")
	agentToolCommonKeys     = keySet("type", "name", "description")
	agentKnowledgeToolKeys  = keySet("type", "name", "description", "knowledgeBaseId", "topK", "scoreThreshold")
	agentHTTPToolKeys       = keySet("type", "name", "description", "method", "url", "headers", "query", "bodyType", "body", "failOnHttpError")
	jsonParseConfigKeys     = keySet("input", "path")
	humanApprovalConfigKeys = keySet("title", "description")
	codeConfigKeys          = keySet("input", "code")
)

func keySet(keys ...string) map[string]struct{} {
	m := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		m[k] = struct{}{}
	}
	return m
}

type parseState struct {
	errs []ValidationError
}

func (s *parseState) add(code, nodeID, edgeID, path, message string) {
	s.errs = append(s.errs, NewValidationError(code, nodeID, edgeID, path, message))
}

func (s *parseState) result() []ValidationError {
	return CapErrors(s.errs)
}

// Parse strictly parses raw definition JSON, fills defaults and validates
// the structural schema and node config shapes/ranges. Graph, template,
// condition and resource rules are checked by package validator.
func Parse(data []byte) (*Definition, []ValidationError) {
	st := &parseState{}
	def := &Definition{}

	if len(data) > MaxDefinitionBytes {
		st.add(CodeSizeExceeded, "", "", "", "工作流定义大小不能超过 512KB")
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil || obj == nil {
		st.add(CodeSchemaInvalid, "", "", "", "工作流定义必须是合法的 JSON 对象")
		return def, st.result()
	}

	st.checkUnknown(obj, topLevelKeys, "", "", "", CodeSchemaInvalid)

	if raw, ok := obj["schemaVersion"]; !ok {
		st.add(CodeSchemaInvalid, "", "", "schemaVersion", "缺少 schemaVersion")
	} else {
		var version int
		if err := json.Unmarshal(raw, &version); err != nil {
			st.add(CodeSchemaInvalid, "", "", "schemaVersion", "schemaVersion 必须是整数")
		} else if version != SchemaVersionV1 {
			st.add(CodeSchemaInvalid, "", "", "schemaVersion", "schemaVersion 必须为 1")
		} else {
			def.SchemaVersion = version
		}
	}

	if raw, ok := obj["nodes"]; !ok {
		st.add(CodeSchemaInvalid, "", "", "nodes", "缺少 nodes")
	} else {
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil || items == nil {
			st.add(CodeSchemaInvalid, "", "", "nodes", "nodes 必须是数组")
		} else {
			if len(items) > MaxNodes {
				st.add(CodeSizeExceeded, "", "", "nodes", "节点数量不能超过 100")
			}
			def.Nodes = make([]Node, 0, len(items))
			for i, item := range items {
				def.Nodes = append(def.Nodes, st.parseNode(i, item))
			}
		}
	}

	if raw, ok := obj["edges"]; !ok {
		st.add(CodeSchemaInvalid, "", "", "edges", "缺少 edges")
	} else {
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil || items == nil {
			st.add(CodeSchemaInvalid, "", "", "edges", "edges 必须是数组")
		} else {
			if len(items) > MaxEdges {
				st.add(CodeSizeExceeded, "", "", "edges", "边数量不能超过 200")
			}
			def.Edges = make([]Edge, 0, len(items))
			for i, item := range items {
				def.Edges = append(def.Edges, st.parseEdge(i, item))
			}
		}
	}

	return def, st.result()
}

func (s *parseState) checkUnknown(obj map[string]json.RawMessage, allowed map[string]struct{}, base, nodeID, edgeID, code string) {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		if _, ok := allowed[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		path := k
		if base != "" {
			path = base + "." + k
		}
		s.add(code, nodeID, edgeID, path, fmt.Sprintf("未知字段 %s", k))
	}
}

func (s *parseState) parseNode(index int, raw json.RawMessage) Node {
	base := fmt.Sprintf("nodes[%d]", index)
	node := Node{}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		s.add(CodeSchemaInvalid, "", "", base, "节点必须是对象")
		return node
	}

	if r, ok := obj["id"]; !ok {
		s.add(CodeSchemaInvalid, "", "", base+".id", "缺少节点 id")
	} else if err := json.Unmarshal(r, &node.ID); err != nil {
		s.add(CodeSchemaInvalid, "", "", base+".id", "节点 id 必须是字符串")
	}
	nodeID := node.ID

	if r, ok := obj["type"]; !ok {
		s.add(CodeSchemaInvalid, nodeID, "", base+".type", "缺少节点 type")
	} else if err := json.Unmarshal(r, &node.Type); err != nil {
		s.add(CodeSchemaInvalid, nodeID, "", base+".type", "节点 type 必须是字符串")
	}

	s.checkUnknown(obj, nodeKeys, base, nodeID, "", CodeSchemaInvalid)

	// Name (defaults to the type's display name).
	node.Name = DefaultNodeName(node.Type)
	if r, ok := obj["name"]; ok && !IsJSONNull(r) {
		var name string
		if err := json.Unmarshal(r, &name); err != nil {
			s.add(CodeSchemaInvalid, nodeID, "", base+".name", "name 必须是字符串")
		} else if n := utf8.RuneCountInString(name); n < 1 || n > 50 {
			s.add(CodeInvalidConfig, nodeID, "", base+".name", "节点名称长度需为 1～50 个字符")
		} else {
			node.Name = name
		}
	}

	// Position.
	node.Position = Position{}
	if r, ok := obj["position"]; ok && !IsJSONNull(r) {
		node.Position = s.parsePosition(base+".position", nodeID, r)
	}

	// Timeout.
	node.TimeoutMs = DefaultTimeoutMs(node.Type)
	if r, ok := obj["timeoutMs"]; ok && !IsJSONNull(r) {
		var timeout int
		if err := json.Unmarshal(r, &timeout); err != nil {
			s.add(CodeSchemaInvalid, nodeID, "", base+".timeoutMs", "timeoutMs 必须是整数")
		} else if timeout < 1000 || timeout > 300000 {
			s.add(CodeInvalidConfig, nodeID, "", base+".timeoutMs", "timeoutMs 取值范围为 1000～300000")
		} else {
			node.TimeoutMs = timeout
		}
	}

	// Retry.
	node.Retry = Retry{MaxAttempts: 1, BackoffMs: 500}
	if r, ok := obj["retry"]; ok && !IsJSONNull(r) {
		if !NodeAllowsRetry(node.Type) {
			s.add(CodeInvalidConfig, nodeID, "", base+".retry", "该节点类型不支持 retry 配置")
		} else {
			node.Retry = s.parseRetry(base+".retry", nodeID, r)
		}
	}

	// Config.
	r, ok := obj["config"]
	if !ok || IsJSONNull(r) {
		s.add(CodeInvalidConfig, nodeID, "", base+".config", "缺少节点 config")
		return node
	}
	var cfgObj map[string]json.RawMessage
	if err := json.Unmarshal(r, &cfgObj); err != nil || cfgObj == nil {
		s.add(CodeInvalidConfig, nodeID, "", base+".config", "节点 config 必须是对象")
		return node
	}
	if !IsKnownNodeType(node.Type) {
		// UNKNOWN_NODE_TYPE is reported by the validator.
		return node
	}
	before := len(s.errs)
	cfg := s.parseConfig(node, base+".config", cfgObj)
	node.Config = cfg
	node.ConfigValid = len(s.errs) == before
	return node
}

func (s *parseState) parsePosition(path, nodeID string, raw json.RawMessage) Position {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		s.add(CodeSchemaInvalid, nodeID, "", path, "position 必须是对象")
		return Position{}
	}
	s.checkUnknown(obj, positionKeys, path, nodeID, "", CodeSchemaInvalid)
	var pos Position
	xRaw, hasX := obj["x"]
	yRaw, hasY := obj["y"]
	if !hasX || !hasY {
		s.add(CodeSchemaInvalid, nodeID, "", path, "position 必须包含 x 和 y")
		return pos
	}
	if err := json.Unmarshal(xRaw, &pos.X); err != nil {
		s.add(CodeSchemaInvalid, nodeID, "", path+".x", "position.x 必须是数字")
	}
	if err := json.Unmarshal(yRaw, &pos.Y); err != nil {
		s.add(CodeSchemaInvalid, nodeID, "", path+".y", "position.y 必须是数字")
	}
	return pos
}

func (s *parseState) parseRetry(path, nodeID string, raw json.RawMessage) Retry {
	retry := Retry{MaxAttempts: 1, BackoffMs: 500}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		s.add(CodeInvalidConfig, nodeID, "", path, "retry 必须是对象")
		return retry
	}
	s.checkUnknown(obj, retryKeys, path, nodeID, "", CodeInvalidConfig)
	if r, ok := obj["maxAttempts"]; ok && !IsJSONNull(r) {
		var v int
		if err := json.Unmarshal(r, &v); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".maxAttempts", "maxAttempts 必须是整数")
		} else if v < 1 || v > MaxRetryMaxAttempts {
			s.add(CodeInvalidConfig, nodeID, "", path+".maxAttempts", "maxAttempts 取值范围为 1～3")
		} else {
			retry.MaxAttempts = v
		}
	}
	if r, ok := obj["backoffMs"]; ok && !IsJSONNull(r) {
		var v int
		if err := json.Unmarshal(r, &v); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".backoffMs", "backoffMs 必须是整数")
		} else if v < 100 || v > 5000 {
			s.add(CodeInvalidConfig, nodeID, "", path+".backoffMs", "backoffMs 取值范围为 100～5000")
		} else {
			retry.BackoffMs = v
		}
	}
	return retry
}

func (s *parseState) parseConfig(node Node, path string, obj map[string]json.RawMessage) NodeConfig {
	switch node.Type {
	case NodeTypeStart:
		return s.parseStartConfig(node.ID, path, obj)
	case NodeTypeEnd:
		return s.parseEndConfig(node.ID, path, obj)
	case NodeTypeLLM:
		return s.parseLLMConfig(node.ID, path, obj)
	case NodeTypeCondition:
		return s.parseConditionConfig(node.ID, path, obj)
	case NodeTypeHTTP:
		return s.parseHTTPConfig(node.ID, path, obj)
	case NodeTypeKnowledge:
		return s.parseKnowledgeConfig(node.ID, path, obj)
	case NodeTypeAgent:
		return s.parseAgentConfig(node.ID, path, obj)
	case NodeTypeJSONParse:
		return s.parseJSONParseConfig(node.ID, path, obj)
	case NodeTypeHumanApproval:
		return s.parseHumanApprovalConfig(node.ID, path, obj)
	case NodeTypeCode:
		return s.parseCodeConfig(node.ID, path, obj)
	default:
		return nil
	}
}

func (s *parseState) parseStartConfig(nodeID, path string, obj map[string]json.RawMessage) *StartConfig {
	s.checkUnknown(obj, startConfigKeys, path, nodeID, "", CodeInvalidConfig)
	cfg := &StartConfig{Inputs: []StartInput{}}
	raw, ok := obj["inputs"]
	if !ok || IsJSONNull(raw) {
		s.add(CodeInvalidConfig, nodeID, "", path+".inputs", "缺少 inputs")
		return cfg
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".inputs", "inputs 必须是数组")
		return cfg
	}
	if len(items) == 0 || len(items) > 20 {
		s.add(CodeInvalidConfig, nodeID, "", path+".inputs", "inputs 数量需为 1～20")
	}
	seen := make(map[string]bool, len(items))
	for i, item := range items {
		itemPath := fmt.Sprintf("%s.inputs[%d]", path, i)
		var inObj map[string]json.RawMessage
		if err := json.Unmarshal(item, &inObj); err != nil || inObj == nil {
			s.add(CodeInvalidConfig, nodeID, "", itemPath, "输入定义必须是对象")
			continue
		}
		s.checkUnknown(inObj, startInputKeys, itemPath, nodeID, "", CodeInvalidConfig)
		input := StartInput{}

		if r, ok := inObj["name"]; !ok {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".name", "缺少输入名称 name")
		} else if err := json.Unmarshal(r, &input.Name); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".name", "name 必须是字符串")
		} else if !inputNamePattern.MatchString(input.Name) || input.Name == ReservedRootRun {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".name", "输入名称需匹配 ^[a-zA-Z_][a-zA-Z0-9_]{0,31}$ 且不能为 run")
		} else if seen[input.Name] {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".name", fmt.Sprintf("输入名称 %s 重复", input.Name))
		} else {
			seen[input.Name] = true
		}

		if r, ok := inObj["type"]; !ok {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".type", "缺少输入类型 type")
		} else if err := json.Unmarshal(r, &input.Type); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".type", "type 必须是字符串")
		} else if !isValidInputType(input.Type) {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".type", "输入类型必须为 string/number/boolean/object/array")
		}

		if r, ok := inObj["required"]; ok && !IsJSONNull(r) {
			if err := json.Unmarshal(r, &input.Required); err != nil {
				s.add(CodeInvalidConfig, nodeID, "", itemPath+".required", "required 必须是布尔值")
			}
		}

		if r, ok := inObj["description"]; ok && !IsJSONNull(r) {
			if err := json.Unmarshal(r, &input.Description); err != nil {
				s.add(CodeInvalidConfig, nodeID, "", itemPath+".description", "description 必须是字符串")
			} else if utf8.RuneCountInString(input.Description) > 200 {
				s.add(CodeInvalidConfig, nodeID, "", itemPath+".description", "description 长度不能超过 200 个字符")
			}
		}

		if r, ok := inObj["default"]; ok {
			input.Default = append(json.RawMessage(nil), r...)
			if !IsJSONNull(r) {
				if input.Required {
					s.add(CodeInvalidConfig, nodeID, "", itemPath+".default", "required 输入不能设置默认值")
				}
				if isValidInputType(input.Type) && !jsonValueMatchesType(r, input.Type) {
					s.add(CodeInvalidConfig, nodeID, "", itemPath+".default", "default 类型必须与输入类型一致")
				}
			}
		}

		cfg.Inputs = append(cfg.Inputs, input)
	}
	return cfg
}

func (s *parseState) parseEndConfig(nodeID, path string, obj map[string]json.RawMessage) *EndConfig {
	s.checkUnknown(obj, endConfigKeys, path, nodeID, "", CodeInvalidConfig)
	cfg := &EndConfig{Outputs: []EndOutput{}}
	raw, ok := obj["outputs"]
	if !ok || IsJSONNull(raw) {
		s.add(CodeInvalidConfig, nodeID, "", path+".outputs", "缺少 outputs")
		return cfg
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".outputs", "outputs 必须是数组")
		return cfg
	}
	if len(items) == 0 || len(items) > 20 {
		s.add(CodeInvalidConfig, nodeID, "", path+".outputs", "outputs 数量需为 1～20")
	}
	seen := make(map[string]bool, len(items))
	for i, item := range items {
		itemPath := fmt.Sprintf("%s.outputs[%d]", path, i)
		var outObj map[string]json.RawMessage
		if err := json.Unmarshal(item, &outObj); err != nil || outObj == nil {
			s.add(CodeInvalidConfig, nodeID, "", itemPath, "输出定义必须是对象")
			continue
		}
		s.checkUnknown(outObj, endOutputKeys, itemPath, nodeID, "", CodeInvalidConfig)
		out := EndOutput{}
		if r, ok := outObj["name"]; !ok {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".name", "缺少输出名称 name")
		} else if err := json.Unmarshal(r, &out.Name); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".name", "name 必须是字符串")
		} else if !inputNamePattern.MatchString(out.Name) {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".name", "输出名称需匹配 ^[a-zA-Z_][a-zA-Z0-9_]{0,31}$")
		} else if seen[out.Name] {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".name", fmt.Sprintf("输出名称 %s 重复", out.Name))
		} else {
			seen[out.Name] = true
		}
		if r, ok := outObj["value"]; !ok {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".value", "缺少输出值 value")
		} else if err := json.Unmarshal(r, &out.Value); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".value", "value 必须是字符串模板")
		} else if utf8.RuneCountInString(out.Value) > 2000 {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".value", "value 长度不能超过 2000 个字符")
		}
		cfg.Outputs = append(cfg.Outputs, out)
	}
	return cfg
}

func (s *parseState) parseLLMConfig(nodeID, path string, obj map[string]json.RawMessage) *LLMConfig {
	s.checkUnknown(obj, llmConfigKeys, path, nodeID, "", CodeInvalidConfig)
	cfg := &LLMConfig{Temperature: 0.7, MaxTokens: 1024}

	if r, ok := obj["modelConfigId"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".modelConfigId", "缺少 modelConfigId")
	} else {
		var id int64
		if err := json.Unmarshal(r, &id); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".modelConfigId", "modelConfigId 必须是整数")
		} else if id <= 0 {
			s.add(CodeInvalidConfig, nodeID, "", path+".modelConfigId", "modelConfigId 必须为正整数")
		} else {
			cfg.ModelConfigID = id
		}
	}

	if r, ok := obj["systemPrompt"]; ok && !IsJSONNull(r) {
		if err := json.Unmarshal(r, &cfg.SystemPrompt); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".systemPrompt", "systemPrompt 必须是字符串")
		} else if utf8.RuneCountInString(cfg.SystemPrompt) > 8000 {
			s.add(CodeInvalidConfig, nodeID, "", path+".systemPrompt", "systemPrompt 长度不能超过 8000 个字符")
		}
	}

	if r, ok := obj["userPrompt"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".userPrompt", "缺少 userPrompt")
	} else if err := json.Unmarshal(r, &cfg.UserPrompt); err != nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".userPrompt", "userPrompt 必须是字符串模板")
	} else if utf8.RuneCountInString(cfg.UserPrompt) > 8000 {
		s.add(CodeInvalidConfig, nodeID, "", path+".userPrompt", "userPrompt 长度不能超过 8000 个字符")
	}

	if r, ok := obj["temperature"]; ok && !IsJSONNull(r) {
		if err := json.Unmarshal(r, &cfg.Temperature); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".temperature", "temperature 必须是数字")
		} else if cfg.Temperature < 0 || cfg.Temperature > 2 {
			s.add(CodeInvalidConfig, nodeID, "", path+".temperature", "temperature 取值范围为 0～2")
		}
	}

	if r, ok := obj["maxTokens"]; ok && !IsJSONNull(r) {
		var v int
		if err := json.Unmarshal(r, &v); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".maxTokens", "maxTokens 必须是整数")
		} else if v < 1 || v > 8192 {
			s.add(CodeInvalidConfig, nodeID, "", path+".maxTokens", "maxTokens 取值范围为 1～8192")
		} else {
			cfg.MaxTokens = v
		}
	}
	return cfg
}

func (s *parseState) parseConditionConfig(nodeID, path string, obj map[string]json.RawMessage) *ConditionConfig {
	s.checkUnknown(obj, conditionConfigKeys, path, nodeID, "", CodeInvalidConfig)
	cfg := &ConditionConfig{}
	r, ok := obj["expression"]
	if !ok || IsJSONNull(r) {
		s.add(CodeInvalidConfig, nodeID, "", path+".expression", "缺少 expression")
		return cfg
	}
	cfg.Expression = append(json.RawMessage(nil), r...)
	return cfg
}

func (s *parseState) parseHTTPConfig(nodeID, path string, obj map[string]json.RawMessage) *HTTPConfig {
	s.checkUnknown(obj, httpConfigKeys, path, nodeID, "", CodeInvalidConfig)
	return s.parseHTTPConfigFields(nodeID, path, obj)
}

// parseHTTPConfigFields parses the http config fields without checking
// unknown keys; callers check the allowed key set (http node or agent http
// tool). It applies the same defaults and validation as a standalone http
// node.
func (s *parseState) parseHTTPConfigFields(nodeID, path string, obj map[string]json.RawMessage) *HTTPConfig {
	cfg := &HTTPConfig{BodyType: BodyTypeNone, FailOnHTTPError: true}

	if r, ok := obj["method"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".method", "缺少 method")
	} else if err := json.Unmarshal(r, &cfg.Method); err != nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".method", "method 必须是字符串")
	} else if !isValidHTTPMethod(cfg.Method) {
		s.add(CodeInvalidConfig, nodeID, "", path+".method", "method 必须为 GET/POST/PUT/PATCH/DELETE")
	}

	if r, ok := obj["url"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".url", "缺少 url")
	} else if err := json.Unmarshal(r, &cfg.URL); err != nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".url", "url 必须是字符串模板")
	} else if cfg.URL == "" {
		s.add(CodeInvalidConfig, nodeID, "", path+".url", "url 不能为空")
	} else if utf8.RuneCountInString(cfg.URL) > 2000 {
		s.add(CodeInvalidConfig, nodeID, "", path+".url", "url 长度不能超过 2000 个字符")
	} else if !validHTTPURLTemplate(cfg.URL) {
		s.add(CodeInvalidConfig, nodeID, "", path+".url", "url 必须以 http:// 或 https:// 开头")
	}

	cfg.Headers = s.parseHTTPKeyValues(nodeID, path+".headers", obj["headers"], true)
	cfg.Query = s.parseHTTPKeyValues(nodeID, path+".query", obj["query"], false)

	if r, ok := obj["bodyType"]; ok && !IsJSONNull(r) {
		if err := json.Unmarshal(r, &cfg.BodyType); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".bodyType", "bodyType 必须是字符串")
		} else if !isValidBodyType(cfg.BodyType) {
			s.add(CodeInvalidConfig, nodeID, "", path+".bodyType", "bodyType 必须为 none/json/text/form")
		}
	}

	bodyRaw, hasBody := obj["body"]
	switch cfg.BodyType {
	case BodyTypeNone:
		if hasBody && !IsJSONNull(bodyRaw) {
			s.add(CodeInvalidConfig, nodeID, "", path+".body", "bodyType=none 时 body 必须为空")
		}
	case BodyTypeJSON:
		if !hasBody {
			s.add(CodeInvalidConfig, nodeID, "", path+".body", "bodyType=json 时必须提供 body")
		} else {
			cfg.BodyRaw = append(json.RawMessage(nil), bodyRaw...)
		}
	case BodyTypeText:
		if !hasBody || IsJSONNull(bodyRaw) {
			s.add(CodeInvalidConfig, nodeID, "", path+".body", "bodyType=text 时必须提供字符串 body")
		} else if err := json.Unmarshal(bodyRaw, &cfg.TextBody); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".body", "bodyType=text 时 body 必须是字符串")
		} else if utf8.RuneCountInString(cfg.TextBody) > 2000 {
			s.add(CodeInvalidConfig, nodeID, "", path+".body", "body 长度不能超过 2000 个字符")
		}
	case BodyTypeForm:
		if !hasBody || IsJSONNull(bodyRaw) {
			s.add(CodeInvalidConfig, nodeID, "", path+".body", "bodyType=form 时必须提供表单数组 body")
		} else {
			cfg.Form = s.parseHTTPKeyValues(nodeID, path+".body", bodyRaw, false)
		}
	}

	if r, ok := obj["failOnHttpError"]; ok && !IsJSONNull(r) {
		if err := json.Unmarshal(r, &cfg.FailOnHTTPError); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".failOnHttpError", "failOnHttpError 必须是布尔值")
		}
	}
	return cfg
}

// parseHTTPKeyValues parses headers, query or form arrays. headers enforces
// key length and forbidden header names; query/form only require non-empty keys.
func (s *parseState) parseHTTPKeyValues(nodeID, path string, raw json.RawMessage, isHeader bool) []HTTPKeyValue {
	if len(raw) == 0 || IsJSONNull(raw) {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		s.add(CodeInvalidConfig, nodeID, "", path, "必须是数组")
		return nil
	}
	if len(items) > 20 {
		s.add(CodeInvalidConfig, nodeID, "", path, "最多 20 项")
	}
	out := make([]HTTPKeyValue, 0, len(items))
	for i, item := range items {
		itemPath := fmt.Sprintf("%s[%d]", path, i)
		var kvObj map[string]json.RawMessage
		if err := json.Unmarshal(item, &kvObj); err != nil || kvObj == nil {
			s.add(CodeInvalidConfig, nodeID, "", itemPath, "必须是 {key, value} 对象")
			continue
		}
		s.checkUnknown(kvObj, httpKVKeys, itemPath, nodeID, "", CodeInvalidConfig)
		kv := HTTPKeyValue{}
		if r, ok := kvObj["key"]; !ok {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".key", "缺少 key")
		} else if err := json.Unmarshal(r, &kv.Key); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".key", "key 必须是字符串")
		} else if isHeader {
			if n := utf8.RuneCountInString(kv.Key); n < 1 || n > 100 {
				s.add(CodeInvalidConfig, nodeID, "", itemPath+".key", "header key 长度需为 1～100 个字符")
			} else if strings.EqualFold(kv.Key, "Host") || strings.EqualFold(kv.Key, "Content-Length") {
				s.add(CodeInvalidConfig, nodeID, "", itemPath+".key", "不允许设置 Host 或 Content-Length 请求头")
			}
		} else if kv.Key == "" {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".key", "key 不能为空")
		}
		if r, ok := kvObj["value"]; !ok {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".value", "缺少 value")
		} else if IsJSONNull(r) {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".value", "value 必须是字符串模板")
		} else if err := json.Unmarshal(r, &kv.Value); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".value", "value 必须是字符串模板")
		} else if utf8.RuneCountInString(kv.Value) > 2000 {
			s.add(CodeInvalidConfig, nodeID, "", itemPath+".value", "value 长度不能超过 2000 个字符")
		}
		out = append(out, kv)
	}
	return out
}

func (s *parseState) parseKnowledgeConfig(nodeID, path string, obj map[string]json.RawMessage) *KnowledgeConfig {
	s.checkUnknown(obj, knowledgeConfigKeys, path, nodeID, "", CodeInvalidConfig)
	cfg := &KnowledgeConfig{TopK: 4, ScoreThreshold: 0}

	if r, ok := obj["knowledgeBaseId"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".knowledgeBaseId", "缺少 knowledgeBaseId")
	} else {
		var id int64
		if err := json.Unmarshal(r, &id); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".knowledgeBaseId", "knowledgeBaseId 必须是整数")
		} else if id <= 0 {
			s.add(CodeInvalidConfig, nodeID, "", path+".knowledgeBaseId", "knowledgeBaseId 必须为正整数")
		} else {
			cfg.KnowledgeBaseID = id
		}
	}

	if r, ok := obj["query"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".query", "缺少 query")
	} else if err := json.Unmarshal(r, &cfg.Query); err != nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".query", "query 必须是字符串模板")
	} else if utf8.RuneCountInString(cfg.Query) > 2000 {
		s.add(CodeInvalidConfig, nodeID, "", path+".query", "query 长度不能超过 2000 个字符")
	}

	if r, ok := obj["topK"]; ok && !IsJSONNull(r) {
		var v int
		if err := json.Unmarshal(r, &v); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".topK", "topK 必须是整数")
		} else if v < 1 || v > 10 {
			s.add(CodeInvalidConfig, nodeID, "", path+".topK", "topK 取值范围为 1～10")
		} else {
			cfg.TopK = v
		}
	}

	if r, ok := obj["scoreThreshold"]; ok && !IsJSONNull(r) {
		if err := json.Unmarshal(r, &cfg.ScoreThreshold); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".scoreThreshold", "scoreThreshold 必须是数字")
		} else if cfg.ScoreThreshold < 0 || cfg.ScoreThreshold > 1 {
			s.add(CodeInvalidConfig, nodeID, "", path+".scoreThreshold", "scoreThreshold 取值范围为 0～1")
		}
	}
	return cfg
}

func (s *parseState) parseAgentConfig(nodeID, path string, obj map[string]json.RawMessage) *AgentConfig {
	s.checkUnknown(obj, agentConfigKeys, path, nodeID, "", CodeInvalidConfig)
	cfg := &AgentConfig{Temperature: 0.7, MaxTokens: 1024, MaxIterations: 5, Tools: []AgentTool{}}

	if r, ok := obj["modelConfigId"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".modelConfigId", "缺少 modelConfigId")
	} else {
		var id int64
		if err := json.Unmarshal(r, &id); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".modelConfigId", "modelConfigId 必须是整数")
		} else if id <= 0 {
			s.add(CodeInvalidConfig, nodeID, "", path+".modelConfigId", "modelConfigId 必须为正整数")
		} else {
			cfg.ModelConfigID = id
		}
	}

	if r, ok := obj["systemPrompt"]; ok && !IsJSONNull(r) {
		if err := json.Unmarshal(r, &cfg.SystemPrompt); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".systemPrompt", "systemPrompt 必须是字符串")
		} else if utf8.RuneCountInString(cfg.SystemPrompt) > 8000 {
			s.add(CodeInvalidConfig, nodeID, "", path+".systemPrompt", "systemPrompt 长度不能超过 8000 个字符")
		}
	}

	if r, ok := obj["userPrompt"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".userPrompt", "缺少 userPrompt")
	} else if err := json.Unmarshal(r, &cfg.UserPrompt); err != nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".userPrompt", "userPrompt 必须是字符串模板")
	} else if utf8.RuneCountInString(cfg.UserPrompt) > 8000 {
		s.add(CodeInvalidConfig, nodeID, "", path+".userPrompt", "userPrompt 长度不能超过 8000 个字符")
	}

	if r, ok := obj["temperature"]; ok && !IsJSONNull(r) {
		if err := json.Unmarshal(r, &cfg.Temperature); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".temperature", "temperature 必须是数字")
		} else if cfg.Temperature < 0 || cfg.Temperature > 2 {
			s.add(CodeInvalidConfig, nodeID, "", path+".temperature", "temperature 取值范围为 0～2")
		}
	}

	if r, ok := obj["maxTokens"]; ok && !IsJSONNull(r) {
		var v int
		if err := json.Unmarshal(r, &v); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".maxTokens", "maxTokens 必须是整数")
		} else if v < 1 || v > 8192 {
			s.add(CodeInvalidConfig, nodeID, "", path+".maxTokens", "maxTokens 取值范围为 1～8192")
		} else {
			cfg.MaxTokens = v
		}
	}

	if r, ok := obj["maxIterations"]; ok && !IsJSONNull(r) {
		var v int
		if err := json.Unmarshal(r, &v); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".maxIterations", "maxIterations 必须是整数")
		} else if v < 1 || v > 10 {
			s.add(CodeInvalidConfig, nodeID, "", path+".maxIterations", "maxIterations 取值范围为 1～10")
		} else {
			cfg.MaxIterations = v
		}
	}

	if r, ok := obj["tools"]; ok && !IsJSONNull(r) {
		var items []json.RawMessage
		if err := json.Unmarshal(r, &items); err != nil || items == nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".tools", "tools 必须是数组")
		} else {
			if len(items) > 5 {
				s.add(CodeInvalidConfig, nodeID, "", path+".tools", "tools 数量不能超过 5")
			}
			seen := make(map[string]bool, len(items))
			for i, item := range items {
				toolPath := fmt.Sprintf("%s.tools[%d]", path, i)
				cfg.Tools = append(cfg.Tools, s.parseAgentTool(nodeID, toolPath, item, seen))
			}
		}
	}
	return cfg
}

func (s *parseState) parseAgentTool(nodeID, path string, raw json.RawMessage, seen map[string]bool) AgentTool {
	tool := AgentTool{}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		s.add(CodeInvalidConfig, nodeID, "", path, "工具定义必须是对象")
		return tool
	}

	if r, ok := obj["name"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".name", "缺少工具名称 name")
	} else if err := json.Unmarshal(r, &tool.Name); err != nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".name", "name 必须是字符串")
	} else if !inputNamePattern.MatchString(tool.Name) {
		s.add(CodeInvalidConfig, nodeID, "", path+".name", "工具名称需匹配 ^[a-zA-Z_][a-zA-Z0-9_]{0,31}$")
	} else if seen[tool.Name] {
		s.add(CodeInvalidConfig, nodeID, "", path+".name", fmt.Sprintf("工具名称 %s 重复", tool.Name))
	} else {
		seen[tool.Name] = true
	}

	if r, ok := obj["description"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".description", "缺少工具描述 description")
	} else if err := json.Unmarshal(r, &tool.Description); err != nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".description", "description 必须是字符串")
	} else if n := utf8.RuneCountInString(tool.Description); n < 1 || n > 200 {
		s.add(CodeInvalidConfig, nodeID, "", path+".description", "description 长度需为 1～200 个字符")
	}

	if r, ok := obj["type"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".type", "缺少工具类型 type")
	} else if err := json.Unmarshal(r, &tool.Type); err != nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".type", "type 必须是字符串")
	} else if tool.Type != AgentToolTypeKnowledge && tool.Type != AgentToolTypeHTTP {
		s.add(CodeInvalidConfig, nodeID, "", path+".type", "type 必须为 knowledge 或 http")
	}

	switch tool.Type {
	case AgentToolTypeKnowledge:
		s.checkUnknown(obj, agentKnowledgeToolKeys, path, nodeID, "", CodeInvalidConfig)
		kt := &AgentKnowledgeTool{TopK: 4, ScoreThreshold: 0}
		if r, ok := obj["knowledgeBaseId"]; !ok {
			s.add(CodeInvalidConfig, nodeID, "", path+".knowledgeBaseId", "缺少 knowledgeBaseId")
		} else {
			var id int64
			if err := json.Unmarshal(r, &id); err != nil {
				s.add(CodeInvalidConfig, nodeID, "", path+".knowledgeBaseId", "knowledgeBaseId 必须是整数")
			} else if id <= 0 {
				s.add(CodeInvalidConfig, nodeID, "", path+".knowledgeBaseId", "knowledgeBaseId 必须为正整数")
			} else {
				kt.KnowledgeBaseID = id
			}
		}
		if r, ok := obj["topK"]; ok && !IsJSONNull(r) {
			var v int
			if err := json.Unmarshal(r, &v); err != nil {
				s.add(CodeInvalidConfig, nodeID, "", path+".topK", "topK 必须是整数")
			} else if v < 1 || v > 10 {
				s.add(CodeInvalidConfig, nodeID, "", path+".topK", "topK 取值范围为 1～10")
			} else {
				kt.TopK = v
			}
		}
		if r, ok := obj["scoreThreshold"]; ok && !IsJSONNull(r) {
			if err := json.Unmarshal(r, &kt.ScoreThreshold); err != nil {
				s.add(CodeInvalidConfig, nodeID, "", path+".scoreThreshold", "scoreThreshold 必须是数字")
			} else if kt.ScoreThreshold < 0 || kt.ScoreThreshold > 1 {
				s.add(CodeInvalidConfig, nodeID, "", path+".scoreThreshold", "scoreThreshold 取值范围为 0～1")
			}
		}
		tool.Knowledge = kt
	case AgentToolTypeHTTP:
		s.checkUnknown(obj, agentHTTPToolKeys, path, nodeID, "", CodeInvalidConfig)
		tool.HTTP = s.parseHTTPConfigFields(nodeID, path, obj)
	default:
		s.checkUnknown(obj, agentToolCommonKeys, path, nodeID, "", CodeInvalidConfig)
	}
	return tool
}

func (s *parseState) parseJSONParseConfig(nodeID, path string, obj map[string]json.RawMessage) *JSONParseConfig {
	s.checkUnknown(obj, jsonParseConfigKeys, path, nodeID, "", CodeInvalidConfig)
	cfg := &JSONParseConfig{}

	if r, ok := obj["input"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".input", "缺少 input")
	} else if IsJSONNull(r) {
		s.add(CodeInvalidConfig, nodeID, "", path+".input", "input 必须是字符串模板")
	} else if err := json.Unmarshal(r, &cfg.Input); err != nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".input", "input 必须是字符串模板")
	} else if utf8.RuneCountInString(cfg.Input) > 2000 {
		s.add(CodeInvalidConfig, nodeID, "", path+".input", "input 长度不能超过 2000 个字符")
	}

	if r, ok := obj["path"]; ok && !IsJSONNull(r) {
		if err := json.Unmarshal(r, &cfg.Path); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".path", "path 必须是字符串")
		} else if utf8.RuneCountInString(cfg.Path) > 200 {
			s.add(CodeInvalidConfig, nodeID, "", path+".path", "path 长度不能超过 200 个字符")
		} else if cfg.Path != "" && !jsonParsePathPattern.MatchString(cfg.Path) {
			s.add(CodeInvalidConfig, nodeID, "", path+".path", "path 格式不合法：仅支持对象键（字母/数字/下划线）与数组下标")
		}
	}
	return cfg
}

func (s *parseState) parseHumanApprovalConfig(nodeID, path string, obj map[string]json.RawMessage) *HumanApprovalConfig {
	s.checkUnknown(obj, humanApprovalConfigKeys, path, nodeID, "", CodeInvalidConfig)
	cfg := &HumanApprovalConfig{}

	if r, ok := obj["title"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".title", "缺少 title")
	} else if IsJSONNull(r) {
		s.add(CodeInvalidConfig, nodeID, "", path+".title", "title 必须是字符串模板")
	} else if err := json.Unmarshal(r, &cfg.Title); err != nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".title", "title 必须是字符串模板")
	} else if utf8.RuneCountInString(cfg.Title) > 200 {
		s.add(CodeInvalidConfig, nodeID, "", path+".title", "title 长度不能超过 200 个字符")
	}

	if r, ok := obj["description"]; ok && !IsJSONNull(r) {
		if err := json.Unmarshal(r, &cfg.Description); err != nil {
			s.add(CodeInvalidConfig, nodeID, "", path+".description", "description 必须是字符串模板")
		} else if utf8.RuneCountInString(cfg.Description) > 2000 {
			s.add(CodeInvalidConfig, nodeID, "", path+".description", "description 长度不能超过 2000 个字符")
		}
	}
	return cfg
}

func (s *parseState) parseCodeConfig(nodeID, path string, obj map[string]json.RawMessage) *CodeConfig {
	s.checkUnknown(obj, codeConfigKeys, path, nodeID, "", CodeInvalidConfig)
	cfg := &CodeConfig{}

	if r, ok := obj["input"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".input", "缺少 input")
	} else if IsJSONNull(r) {
		s.add(CodeInvalidConfig, nodeID, "", path+".input", "input 必须是字符串模板")
	} else if err := json.Unmarshal(r, &cfg.Input); err != nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".input", "input 必须是字符串模板")
	} else if utf8.RuneCountInString(cfg.Input) > 2000 {
		s.add(CodeInvalidConfig, nodeID, "", path+".input", "input 长度不能超过 2000 个字符")
	}

	if r, ok := obj["code"]; !ok {
		s.add(CodeInvalidConfig, nodeID, "", path+".code", "缺少 code")
	} else if IsJSONNull(r) {
		s.add(CodeInvalidConfig, nodeID, "", path+".code", "code 必须是字符串")
	} else if err := json.Unmarshal(r, &cfg.Code); err != nil {
		s.add(CodeInvalidConfig, nodeID, "", path+".code", "code 必须是字符串")
	} else if strings.TrimSpace(cfg.Code) == "" {
		s.add(CodeInvalidConfig, nodeID, "", path+".code", "code 不能为空")
	} else if utf8.RuneCountInString(cfg.Code) > 4000 {
		s.add(CodeInvalidConfig, nodeID, "", path+".code", "code 长度不能超过 4000 个字符")
	}
	return cfg
}

func (s *parseState) parseEdge(index int, raw json.RawMessage) Edge {
	base := fmt.Sprintf("edges[%d]", index)
	edge := Edge{}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		s.add(CodeSchemaInvalid, "", "", base, "边必须是对象")
		return edge
	}
	fields := []struct {
		name string
		dst  *string
	}{
		{"id", &edge.ID},
		{"source", &edge.Source},
		{"sourceHandle", &edge.SourceHandle},
		{"target", &edge.Target},
		{"targetHandle", &edge.TargetHandle},
	}
	for _, f := range fields {
		r, ok := obj[f.name]
		if !ok {
			s.add(CodeSchemaInvalid, "", edge.ID, base+"."+f.name, fmt.Sprintf("缺少 %s", f.name))
			continue
		}
		if err := json.Unmarshal(r, f.dst); err != nil {
			s.add(CodeSchemaInvalid, "", edge.ID, base+"."+f.name, fmt.Sprintf("%s 必须是字符串", f.name))
		}
	}
	s.checkUnknown(obj, edgeKeys, base, "", edge.ID, CodeSchemaInvalid)
	return edge
}

func isValidInputType(t string) bool {
	switch t {
	case InputTypeString, InputTypeNumber, InputTypeBoolean, InputTypeObject, InputTypeArray:
		return true
	default:
		return false
	}
}

func jsonValueMatchesType(raw json.RawMessage, typ string) bool {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return false
	}
	switch typ {
	case InputTypeString:
		_, ok := v.(string)
		return ok
	case InputTypeNumber:
		_, ok := v.(float64)
		return ok
	case InputTypeBoolean:
		_, ok := v.(bool)
		return ok
	case InputTypeObject:
		_, ok := v.(map[string]any)
		return ok
	case InputTypeArray:
		_, ok := v.([]any)
		return ok
	default:
		return false
	}
}

func isValidHTTPMethod(m string) bool {
	switch m {
	case HTTPMethodGet, HTTPMethodPost, HTTPMethodPut, HTTPMethodPatch, HTTPMethodDelete:
		return true
	default:
		return false
	}
}

func isValidBodyType(t string) bool {
	switch t {
	case BodyTypeNone, BodyTypeJSON, BodyTypeText, BodyTypeForm:
		return true
	default:
		return false
	}
}

// validHTTPURLTemplate accepts literal http(s) URLs and URLs that begin with
// a template ({{ ... }}) so the scheme can be produced dynamically; the
// runtime enforces http/https regardless.
func validHTTPURLTemplate(u string) bool {
	lower := strings.ToLower(u)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return true
	}
	return strings.HasPrefix(u, "{{")
}
