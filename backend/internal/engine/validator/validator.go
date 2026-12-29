// Package validator implements all workflow validation rules from
// docs/workflow-engine.md section 8. Validation is pure: resource ownership
// is supplied through ValidateContext.
package validator

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zhian9/FlowPilot/backend/internal/engine/condition"
	"github.com/zhian9/FlowPilot/backend/internal/engine/definition"
	"github.com/zhian9/FlowPilot/backend/internal/engine/graph"
	"github.com/zhian9/FlowPilot/backend/internal/engine/template"
)

// ValidateContext carries resource IDs owned by the current user.
type ValidateContext = definition.ValidateContext

// ValidateJSON parses and fully validates raw definition JSON. Parse errors
// and semantic validation errors are returned together, capped at 100.
func ValidateJSON(data []byte, ctx ValidateContext) (*definition.Definition, []definition.ValidationError) {
	def, parseErrs := definition.Parse(data)
	var valErrs []definition.ValidationError
	if len(def.Nodes) > 0 || len(def.Edges) > 0 {
		valErrs = Validate(def, ctx)
	}
	all := make([]definition.ValidationError, 0, len(parseErrs)+len(valErrs))
	all = append(all, parseErrs...)
	all = append(all, valErrs...)
	return def, definition.CapErrors(all)
}

// Validate runs the semantic validation rules on a parsed definition.
func Validate(def *definition.Definition, ctx ValidateContext) []definition.ValidationError {
	if def == nil {
		return []definition.ValidationError{
			definition.NewValidationError(definition.CodeSchemaInvalid, "", "", "", "工作流定义不能为空"),
		}
	}
	v := &validator{
		def:         def,
		ctx:         ctx,
		nodeIndex:   make(map[string]int),
		nodeByID:    make(map[string]*definition.Node),
		edgeIDs:     make(map[string]struct{}),
		edgeTuples:  make(map[string]struct{}),
		condHandles: make(map[string]map[string]int),
		allowEdge:   make(map[int]bool),
	}
	v.run()
	return definition.CapErrors(v.errs)
}

type validator struct {
	def         *definition.Definition
	ctx         ValidateContext
	errs        []definition.ValidationError
	nodeIndex   map[string]int
	nodeByID    map[string]*definition.Node
	edgeIDs     map[string]struct{}
	edgeTuples  map[string]struct{}
	condHandles map[string]map[string]int
	allowEdge   map[int]bool

	g *graph.Graph
	// dominators maps node ID -> set of nodes dominating it, computed from the
	// first start node (end output references must be dominated).
	dominators map[string]map[string]bool
}

func (v *validator) add(code, nodeID, edgeID, path, message string) {
	v.errs = append(v.errs, definition.NewValidationError(code, nodeID, edgeID, path, message))
}

func (v *validator) firstNodeIndex(id string) (int, bool) {
	idx, ok := v.nodeIndex[id]
	return idx, ok
}

func (v *validator) isFirstOccurrence(i int, n *definition.Node) bool {
	if n.ID == "" {
		return false
	}
	idx, ok := v.nodeIndex[n.ID]
	return ok && idx == i
}

func (v *validator) run() {
	v.validateNodes()
	v.validateEdges()
	v.validateStartEndCounts()
	v.validateDegrees()
	v.validateGraph()
	v.validateConditionHandles()
	v.validateTemplatesAndResources()
}

func (v *validator) validateNodes() {
	for i := range v.def.Nodes {
		n := &v.def.Nodes[i]
		base := fmt.Sprintf("nodes[%d]", i)

		if !definition.IsValidNodeID(n.ID) {
			v.add(definition.CodeInvalidNodeID, n.ID, "", base+".id",
				fmt.Sprintf("节点 ID %q 不合法（需匹配 ^[a-zA-Z][a-zA-Z0-9_]{0,31}$ 且不能为 run/sys）", n.ID))
		}
		if n.ID != "" {
			if _, seen := v.nodeIndex[n.ID]; seen {
				v.add(definition.CodeDuplicateNodeID, n.ID, "", base+".id", fmt.Sprintf("节点 ID %s 重复", n.ID))
			} else {
				v.nodeIndex[n.ID] = i
				v.nodeByID[n.ID] = n
			}
		}
		if n.Type != "" && !definition.IsKnownNodeType(n.Type) {
			v.add(definition.CodeUnknownNodeType, n.ID, "", base+".type", fmt.Sprintf("不支持的节点类型 %s", n.Type))
		}
	}
}

func (v *validator) validateEdges() {
	for i := range v.def.Edges {
		e := &v.def.Edges[i]
		base := fmt.Sprintf("edges[%d]", i)
		edgeID := e.ID

		if !definition.IsValidEdgeID(e.ID) {
			v.add(definition.CodeInvalidEdgeID, "", edgeID, base+".id",
				fmt.Sprintf("边 ID %q 不合法（需匹配 ^[a-zA-Z0-9_-]{1,64}$）", e.ID))
		} else if _, seen := v.edgeIDs[e.ID]; seen {
			v.add(definition.CodeDuplicateEdgeID, "", edgeID, base+".id", fmt.Sprintf("边 ID %s 重复", e.ID))
		} else {
			v.edgeIDs[e.ID] = struct{}{}
		}

		src, srcOK := v.nodeByID[e.Source]
		tgt, tgtOK := v.nodeByID[e.Target]
		if !srcOK || !tgtOK {
			path := base
			if !srcOK {
				path = base + ".source"
			} else {
				path = base + ".target"
			}
			v.add(definition.CodeEdgeEndpointNotFound, "", edgeID, path,
				fmt.Sprintf("边 %s 引用了不存在的节点（source=%s, target=%s）", e.ID, e.Source, e.Target))
		}
		if srcOK && tgtOK && e.Source == e.Target {
			v.add(definition.CodeSelfLoop, e.Source, edgeID, base, fmt.Sprintf("节点 %s 存在自环边", e.Source))
		}
		if e.Source != "" && e.SourceHandle != "" && e.Target != "" {
			tuple := e.Source + "\x00" + e.SourceHandle + "\x00" + e.Target
			if _, seen := v.edgeTuples[tuple]; seen {
				v.add(definition.CodeDuplicateEdge, "", edgeID, base,
					fmt.Sprintf("重复的边：%s -[%s]-> %s", e.Source, e.SourceHandle, e.Target))
			} else {
				v.edgeTuples[tuple] = struct{}{}
			}
		}

		if srcOK {
			switch src.Type {
			case definition.NodeTypeEnd:
				v.add(definition.CodeInvalidEndEdge, src.ID, edgeID, base+".source",
					fmt.Sprintf("end 节点 %s 不能有出边", src.ID))
			case definition.NodeTypeStart, definition.NodeTypeLLM, definition.NodeTypeHTTP, definition.NodeTypeKnowledge, definition.NodeTypeAgent, definition.NodeTypeJSONParse, definition.NodeTypeHumanApproval, definition.NodeTypeCode:
				if e.SourceHandle != "out" {
					v.add(definition.CodeInvalidHandle, src.ID, edgeID, base+".sourceHandle",
						fmt.Sprintf("节点 %s 的 sourceHandle 必须为 out", src.ID))
				}
			case definition.NodeTypeCondition:
				if e.SourceHandle != "true" && e.SourceHandle != "false" {
					v.add(definition.CodeInvalidHandle, src.ID, edgeID, base+".sourceHandle",
						fmt.Sprintf("condition 节点 %s 的 sourceHandle 必须为 true 或 false", src.ID))
				} else {
					if v.condHandles[src.ID] == nil {
						v.condHandles[src.ID] = make(map[string]int)
					}
					v.condHandles[src.ID][e.SourceHandle]++
				}
			}
		}

		if tgtOK {
			if tgt.Type == definition.NodeTypeStart {
				v.add(definition.CodeInvalidStartEdge, tgt.ID, edgeID, base+".target",
					fmt.Sprintf("start 节点 %s 不能有入边", tgt.ID))
			} else if e.TargetHandle != "in" {
				v.add(definition.CodeInvalidHandle, tgt.ID, edgeID, base+".targetHandle",
					fmt.Sprintf("边 %s 的 targetHandle 必须为 in", e.ID))
			}
		}

		if srcOK && tgtOK {
			v.allowEdge[i] = true
		}
	}
}

func (v *validator) validateStartEndCounts() {
	starts, ends := 0, 0
	for i := range v.def.Nodes {
		switch v.def.Nodes[i].Type {
		case definition.NodeTypeStart:
			starts++
		case definition.NodeTypeEnd:
			ends++
		}
	}
	if starts == 0 {
		v.add(definition.CodeMissingStart, "", "", "nodes", "缺少 start 节点")
	}
	if starts > 1 {
		v.add(definition.CodeMultipleStart, "", "", "nodes", "只能有一个 start 节点")
	}
	if ends == 0 {
		v.add(definition.CodeMissingEnd, "", "", "nodes", "缺少 end 节点")
	}
	if ends > 10 {
		v.add(definition.CodeTooManyEnd, "", "", "nodes", "end 节点数量不能超过 10 个")
	}
}

func (v *validator) validateDegrees() {
	inCount := make(map[string]int)
	outCount := make(map[string]int)
	for i := range v.def.Edges {
		if !v.allowEdge[i] {
			continue
		}
		e := &v.def.Edges[i]
		outCount[e.Source]++
		inCount[e.Target]++
	}
	for i := range v.def.Nodes {
		n := &v.def.Nodes[i]
		if !v.isFirstOccurrence(i, n) {
			continue
		}
		base := fmt.Sprintf("nodes[%d]", i)
		if n.Type != definition.NodeTypeStart && inCount[n.ID] == 0 {
			v.add(definition.CodeMissingIncoming, n.ID, "", base, fmt.Sprintf("节点 %s 缺少入边", n.ID))
		}
		if n.Type != definition.NodeTypeEnd && outCount[n.ID] == 0 {
			v.add(definition.CodeMissingOutgoing, n.ID, "", base, fmt.Sprintf("节点 %s 缺少出边", n.ID))
		}
	}
}

func (v *validator) validateGraph() {
	v.g = graph.Build(v.def)
	for i := range v.def.Nodes {
		if v.def.Nodes[i].Type == definition.NodeTypeStart && v.def.Nodes[i].ID != "" {
			v.dominators = v.g.Dominators(v.def.Nodes[i].ID)
			break
		}
	}

	if cycle := v.g.FindCycle(); cycle != nil {
		nodeID := cycle[0]
		path := "nodes"
		if idx, ok := v.firstNodeIndex(nodeID); ok {
			path = fmt.Sprintf("nodes[%d]", idx)
		}
		v.add(definition.CodeGraphCycle, nodeID, "", path,
			"工作流中存在环："+strings.Join(cycle, " → "))
	}

	reachable := v.g.ReachableFromTypes(definition.NodeTypeStart)
	canReachEnd := v.g.CanReachEnd()
	for i := range v.def.Nodes {
		n := &v.def.Nodes[i]
		if !v.isFirstOccurrence(i, n) {
			continue
		}
		base := fmt.Sprintf("nodes[%d]", i)
		if !reachable[n.ID] {
			v.add(definition.CodeUnreachableNode, n.ID, "", base, fmt.Sprintf("节点 %s 从 start 不可达", n.ID))
		}
		if !canReachEnd[n.ID] {
			v.add(definition.CodeCannotReachEnd, n.ID, "", base, fmt.Sprintf("节点 %s 无法到达任何 end 节点", n.ID))
		}
	}
}

func (v *validator) validateConditionHandles() {
	for i := range v.def.Nodes {
		n := &v.def.Nodes[i]
		if !v.isFirstOccurrence(i, n) || n.Type != definition.NodeTypeCondition {
			continue
		}
		handles := v.condHandles[n.ID]
		if handles["true"] != 1 || handles["false"] != 1 {
			v.add(definition.CodeInvalidHandle, n.ID, "", fmt.Sprintf("nodes[%d]", i),
				fmt.Sprintf("condition 节点 %s 的 true 与 false 出边必须各有且仅有一条", n.ID))
		}
	}
}

type templateField struct {
	path  string
	value string
}

func (v *validator) validateTemplatesAndResources() {
	for i := range v.def.Nodes {
		n := &v.def.Nodes[i]
		if !v.isFirstOccurrence(i, n) || !definition.IsKnownNodeType(n.Type) || !n.ConfigValid || n.Config == nil {
			continue
		}
		base := fmt.Sprintf("nodes[%d].config", i)
		isEnd := n.Type == definition.NodeTypeEnd
		if cfg, ok := n.Config.(*definition.ConditionConfig); ok {
			v.validateConditionNode(i, n, cfg)
		}
		for _, tf := range collectTemplateFields(n, base) {
			v.validateTemplate(n, tf.path, tf.value, isEnd)
		}
		v.validateResourceRefs(i, n, base)
	}
}

func collectTemplateFields(n *definition.Node, base string) []templateField {
	var out []templateField
	add := func(path, value string) {
		out = append(out, templateField{path: path, value: value})
	}
	switch cfg := n.Config.(type) {
	case *definition.EndConfig:
		for j, o := range cfg.Outputs {
			add(fmt.Sprintf("%s.outputs[%d].value", base, j), o.Value)
		}
	case *definition.LLMConfig:
		if cfg.SystemPrompt != "" {
			add(base+".systemPrompt", cfg.SystemPrompt)
		}
		add(base+".userPrompt", cfg.UserPrompt)
	case *definition.ConditionConfig:
		// Handled separately (INVALID_CONDITION) by validateTemplateFieldsForCondition.
	case *definition.HTTPConfig:
		collectHTTPConfigTemplates(base, cfg, &out)
	case *definition.KnowledgeConfig:
		add(base+".query", cfg.Query)
	case *definition.JSONParseConfig:
		add(base+".input", cfg.Input)
	case *definition.HumanApprovalConfig:
		add(base+".title", cfg.Title)
		if cfg.Description != "" {
			add(base+".description", cfg.Description)
		}
	case *definition.CodeConfig:
		add(base+".input", cfg.Input)
	case *definition.AgentConfig:
		if cfg.SystemPrompt != "" {
			add(base+".systemPrompt", cfg.SystemPrompt)
		}
		add(base+".userPrompt", cfg.UserPrompt)
		for j, tool := range cfg.Tools {
			if tool.Type != definition.AgentToolTypeHTTP || tool.HTTP == nil {
				continue
			}
			tp := fmt.Sprintf("%s.tools[%d]", base, j)
			collectHTTPConfigTemplates(tp, tool.HTTP, &out)
		}
	}
	return out
}

func collectHTTPConfigTemplates(base string, cfg *definition.HTTPConfig, out *[]templateField) {
	add := func(path, value string) {
		*out = append(*out, templateField{path: path, value: value})
	}
	add(base+".url", cfg.URL)
	for j, h := range cfg.Headers {
		add(fmt.Sprintf("%s.headers[%d].value", base, j), h.Value)
	}
	for j, q := range cfg.Query {
		add(fmt.Sprintf("%s.query[%d].value", base, j), q.Value)
	}
	switch cfg.BodyType {
	case definition.BodyTypeText:
		add(base+".body", cfg.TextBody)
	case definition.BodyTypeJSON:
		var parsed any
		if err := json.Unmarshal(cfg.BodyRaw, &parsed); err == nil {
			collectJSONTemplates(base+".body", parsed, out)
		}
	case definition.BodyTypeForm:
		for j, f := range cfg.Form {
			add(fmt.Sprintf("%s.body[%d].value", base, j), f.Value)
		}
	}
}

func collectJSONTemplates(path string, value any, out *[]templateField) {
	switch x := value.(type) {
	case string:
		*out = append(*out, templateField{path: path, value: x})
	case map[string]any:
		for k, child := range x {
			collectJSONTemplates(path+"."+k, child, out)
		}
	case []any:
		for i, child := range x {
			collectJSONTemplates(fmt.Sprintf("%s[%d]", path, i), child, out)
		}
	}
}

// validateConditionTemplateFields validates a condition node's expression
// (INVALID_CONDITION) and returns its template fields. Called from
// validateTemplatesAndResources via validateTemplateFields wrapper.
func (v *validator) validateConditionNode(i int, n *definition.Node, cfg *definition.ConditionConfig) {
	base := fmt.Sprintf("nodes[%d].config.expression", i)
	expr, problems := condition.Parse(cfg.Expression)
	for _, p := range problems {
		path := base
		if p.Path != "" {
			path = base + "." + p.Path
		}
		v.add(definition.CodeInvalidCondition, n.ID, "", path, p.Message)
	}
	if expr == nil {
		return
	}
	for _, tf := range expr.TemplateFields() {
		path := base
		if tf.Path != "" {
			path = base + "." + tf.Path
		}
		v.validateTemplate(n, path, tf.Value, false)
	}
}

func (v *validator) validateTemplate(n *definition.Node, path, value string, isEnd bool) {
	tmpl, err := template.Parse(value)
	if err != nil {
		v.add(definition.CodeTemplateSyntax, n.ID, "", path, err.Error())
		return
	}
	for _, ref := range tmpl.References() {
		root := ref.Root
		if root == definition.ReservedRootRun {
			if len(ref.Segments) == 0 {
				v.add(definition.CodeInvalidVariableRef, n.ID, "", path,
					fmt.Sprintf("run 引用必须包含字段（run.id / run.mode / run.triggerSource）：{{ %s }}", ref.Expr))
				continue
			}
			seg := ref.Segments[0]
			if seg.IsIndex {
				v.add(definition.CodeInvalidVariableRef, n.ID, "", path,
					fmt.Sprintf("run 不支持下标访问：{{ %s }}", ref.Expr))
				continue
			}
			switch seg.Key {
			case "id", "mode", "triggerSource":
			default:
				v.add(definition.CodeInvalidVariableRef, n.ID, "", path,
					fmt.Sprintf("run 不存在字段 %s：{{ %s }}", seg.Key, ref.Expr))
			}
			continue
		}
		if _, exists := v.nodeByID[root]; !exists {
			v.add(definition.CodeInvalidVariableRef, n.ID, "", path,
				fmt.Sprintf("引用路径的根 %s 不是节点 ID 或 run：{{ %s }}", root, ref.Expr))
			continue
		}
		if !v.g.IsAncestor(root, n.ID) {
			v.add(definition.CodeNonAncestorRef, n.ID, "", path,
				fmt.Sprintf("节点 %s 引用了非祖先节点 %s：{{ %s }}", n.ID, root, ref.Expr))
			continue
		}
		if isEnd && !graph.IsDominator(v.dominators, n.ID, root) {
			v.add(definition.CodeNonAncestorRef, n.ID, "", path,
				fmt.Sprintf("end 节点引用的节点 %s 不支配该 end（存在从 start 到该 end 的路径绕过它，运行时可能被跳过）：{{ %s }}", root, ref.Expr))
		}
	}
}

func (v *validator) validateResourceRefs(i int, n *definition.Node, base string) {
	switch cfg := n.Config.(type) {
	case *definition.LLMConfig:
		if _, ok := v.ctx.ChatModelConfigIDs[cfg.ModelConfigID]; !ok {
			v.add(definition.CodeModelConfigNotFound, n.ID, "", base+".modelConfigId",
				fmt.Sprintf("模型配置 %d 不存在或不属于当前用户的 chat 配置", cfg.ModelConfigID))
		}
	case *definition.KnowledgeConfig:
		if _, ok := v.ctx.KnowledgeBaseIDs[cfg.KnowledgeBaseID]; !ok {
			v.add(definition.CodeKnowledgeBaseNotFound, n.ID, "", base+".knowledgeBaseId",
				fmt.Sprintf("知识库 %d 不存在或不属于当前用户", cfg.KnowledgeBaseID))
		}
	case *definition.AgentConfig:
		if _, ok := v.ctx.ChatModelConfigIDs[cfg.ModelConfigID]; !ok {
			v.add(definition.CodeModelConfigNotFound, n.ID, "", base+".modelConfigId",
				fmt.Sprintf("模型配置 %d 不存在或不属于当前用户的 chat 配置", cfg.ModelConfigID))
		}
		for j, tool := range cfg.Tools {
			if tool.Type != definition.AgentToolTypeKnowledge || tool.Knowledge == nil {
				continue
			}
			if _, ok := v.ctx.KnowledgeBaseIDs[tool.Knowledge.KnowledgeBaseID]; !ok {
				v.add(definition.CodeKnowledgeBaseNotFound, n.ID, "", fmt.Sprintf("%s.tools[%d].knowledgeBaseId", base, j),
					fmt.Sprintf("知识库 %d 不存在或不属于当前用户", tool.Knowledge.KnowledgeBaseID))
			}
		}
	}
}
