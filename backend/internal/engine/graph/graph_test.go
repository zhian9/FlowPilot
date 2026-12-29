package graph

import (
	"reflect"
	"testing"

	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
)

func buildDef() *definition.Definition {
	return &definition.Definition{
		SchemaVersion: 1,
		Nodes: []definition.Node{
			{ID: "start_1", Type: definition.NodeTypeStart, ConfigValid: true, Config: &definition.StartConfig{}},
			{ID: "a", Type: definition.NodeTypeLLM, ConfigValid: true, Config: &definition.LLMConfig{}},
			{ID: "cond", Type: definition.NodeTypeCondition, ConfigValid: true, Config: &definition.ConditionConfig{}},
			{ID: "b", Type: definition.NodeTypeHTTP, ConfigValid: true, Config: &definition.HTTPConfig{}},
			{ID: "c", Type: definition.NodeTypeHTTP, ConfigValid: true, Config: &definition.HTTPConfig{}},
			{ID: "end_true", Type: definition.NodeTypeEnd, ConfigValid: true, Config: &definition.EndConfig{}},
			{ID: "end_false", Type: definition.NodeTypeEnd, ConfigValid: true, Config: &definition.EndConfig{}},
			{ID: "orphan", Type: definition.NodeTypeHTTP, ConfigValid: true, Config: &definition.HTTPConfig{}},
		},
		Edges: []definition.Edge{
			{ID: "e1", Source: "start_1", SourceHandle: "out", Target: "a", TargetHandle: "in"},
			{ID: "e2", Source: "a", SourceHandle: "out", Target: "cond", TargetHandle: "in"},
			{ID: "e3", Source: "cond", SourceHandle: "true", Target: "b", TargetHandle: "in"},
			{ID: "e4", Source: "cond", SourceHandle: "false", Target: "c", TargetHandle: "in"},
			{ID: "e5", Source: "b", SourceHandle: "out", Target: "end_true", TargetHandle: "in"},
			{ID: "e6", Source: "c", SourceHandle: "out", Target: "end_false", TargetHandle: "in"},
		},
	}
}

func TestTopoSort(t *testing.T) {
	t.Parallel()
	g := Build(buildDef())
	order, ok := g.TopoSort()
	if !ok {
		t.Fatal("TopoSort() ok = false, want true")
	}
	if len(order) != len(g.Nodes) {
		t.Fatalf("order length = %d, want %d", len(order), len(g.Nodes))
	}
	pos := make(map[string]int, len(order))
	for i, id := range order {
		pos[id] = i
	}
	for _, e := range g.Out {
		for _, edge := range e {
			if pos[edge.Source] >= pos[edge.Target] {
				t.Errorf("topological order violated: %s before %s", edge.Source, edge.Target)
			}
		}
	}
}

func TestTopoSortCycle(t *testing.T) {
	t.Parallel()
	def := &definition.Definition{
		Nodes: []definition.Node{
			{ID: "a", Type: definition.NodeTypeLLM},
			{ID: "b", Type: definition.NodeTypeLLM},
		},
		Edges: []definition.Edge{
			{ID: "e1", Source: "a", Target: "b"},
			{ID: "e2", Source: "b", Target: "a"},
		},
	}
	g := Build(def)
	if order, ok := g.TopoSort(); ok || order != nil {
		t.Errorf("TopoSort() = %v, %v; want nil, false", order, ok)
	}
}

func TestFindCycle(t *testing.T) {
	t.Parallel()
	t.Run("three node cycle", func(t *testing.T) {
		t.Parallel()
		def := &definition.Definition{
			Nodes: []definition.Node{
				{ID: "a", Type: definition.NodeTypeLLM},
				{ID: "b", Type: definition.NodeTypeLLM},
				{ID: "c", Type: definition.NodeTypeLLM},
			},
			Edges: []definition.Edge{
				{ID: "e1", Source: "a", Target: "b"},
				{ID: "e2", Source: "b", Target: "c"},
				{ID: "e3", Source: "c", Target: "a"},
			},
		}
		cycle := Build(def).FindCycle()
		want := []string{"a", "b", "c", "a"}
		if !reflect.DeepEqual(cycle, want) {
			t.Errorf("FindCycle() = %v, want %v", cycle, want)
		}
	})

	t.Run("self loop", func(t *testing.T) {
		t.Parallel()
		def := &definition.Definition{
			Nodes: []definition.Node{{ID: "a", Type: definition.NodeTypeLLM}},
			Edges: []definition.Edge{{ID: "e1", Source: "a", Target: "a"}},
		}
		cycle := Build(def).FindCycle()
		if !reflect.DeepEqual(cycle, []string{"a", "a"}) {
			t.Errorf("FindCycle() = %v, want [a a]", cycle)
		}
	})

	t.Run("acyclic", func(t *testing.T) {
		t.Parallel()
		if cycle := Build(buildDef()).FindCycle(); cycle != nil {
			t.Errorf("FindCycle() = %v, want nil", cycle)
		}
	})
}

func TestReachabilityAndAncestors(t *testing.T) {
	t.Parallel()
	g := Build(buildDef())

	reach := g.Reachable("start_1")
	for _, id := range []string{"start_1", "a", "cond", "b", "c", "end_true", "end_false"} {
		if !reach[id] {
			t.Errorf("Reachable(start_1)[%s] = false, want true", id)
		}
	}
	if reach["orphan"] {
		t.Error("Reachable(start_1)[orphan] = true, want false")
	}
	if r := g.Reachable("missing"); len(r) != 0 {
		t.Errorf("Reachable(missing) = %v, want empty", r)
	}

	fromStarts := g.ReachableFromTypes(definition.NodeTypeStart)
	if !fromStarts["b"] || fromStarts["orphan"] {
		t.Errorf("ReachableFromTypes(start) = %v", fromStarts)
	}

	anc := g.Ancestors("end_true")
	for _, id := range []string{"start_1", "a", "cond", "b"} {
		if !anc[id] {
			t.Errorf("Ancestors(end_true)[%s] = false, want true", id)
		}
	}
	if anc["end_true"] {
		t.Error("Ancestors(end_true) includes itself")
	}
	if anc["c"] || anc["end_false"] || anc["orphan"] {
		t.Errorf("Ancestors(end_true) has unexpected nodes: %v", anc)
	}
	if !g.IsAncestor("cond", "end_true") {
		t.Error("IsAncestor(cond, end_true) = false")
	}
	if g.IsAncestor("end_true", "end_true") {
		t.Error("IsAncestor(self) = true")
	}
	if g.IsAncestor("b", "c") {
		t.Error("IsAncestor(b, c) = true")
	}

	if !g.HasConditionAncestor("b") || !g.HasConditionAncestor("end_true") {
		t.Error("nodes under condition should have a condition ancestor")
	}
	if g.HasConditionAncestor("cond") || g.HasConditionAncestor("a") {
		t.Error("unexpected condition ancestor")
	}
	if g.AlwaysExecutes("b") {
		t.Error("AlwaysExecutes(b) = true, want false")
	}
	if !g.AlwaysExecutes("a") || !g.AlwaysExecutes("cond") {
		t.Error("nodes without condition ancestors should always execute")
	}
	if g.AlwaysExecutes("missing") {
		t.Error("AlwaysExecutes(missing) = true")
	}

	canReachEnd := g.CanReachEnd()
	for _, id := range []string{"start_1", "a", "cond", "b", "c", "end_true", "end_false"} {
		if !canReachEnd[id] {
			t.Errorf("CanReachEnd()[%s] = false, want true", id)
		}
	}
	if canReachEnd["orphan"] {
		t.Error("CanReachEnd()[orphan] = true, want false")
	}
}

func TestOutgoingHandles(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		node  *definition.Node
		want  []string
		valid map[string]bool
	}{
		{name: "start", node: &definition.Node{Type: definition.NodeTypeStart}, want: []string{"out"}, valid: map[string]bool{"out": true, "true": false}},
		{name: "llm", node: &definition.Node{Type: definition.NodeTypeLLM}, want: []string{"out"}, valid: map[string]bool{"out": true, "in": false}},
		{name: "http", node: &definition.Node{Type: definition.NodeTypeHTTP}, want: []string{"out"}, valid: map[string]bool{"out": true}},
		{name: "knowledge", node: &definition.Node{Type: definition.NodeTypeKnowledge}, want: []string{"out"}, valid: map[string]bool{"out": true}},
		{name: "condition", node: &definition.Node{Type: definition.NodeTypeCondition}, want: []string{"true", "false"}, valid: map[string]bool{"true": true, "false": true, "out": false}},
		{name: "end", node: &definition.Node{Type: definition.NodeTypeEnd}, want: nil, valid: map[string]bool{"out": false, "true": false}},
		{name: "nil", node: nil, want: nil, valid: map[string]bool{"out": false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := OutgoingHandles(tt.node)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("OutgoingHandles() = %v, want %v", got, tt.want)
			}
			for handle, want := range tt.valid {
				if got := IsValidSourceHandle(tt.node, handle); got != want {
					t.Errorf("IsValidSourceHandle(%q) = %v, want %v", handle, got, want)
				}
			}
		})
	}
}

func TestDominators(t *testing.T) {
	t.Parallel()
	t.Run("branch workflow", func(t *testing.T) {
		t.Parallel()
		g := Build(buildDef())
		dom := g.Dominators("start_1")
		// Path to b: start_1 -> a -> cond -> b; all of these dominate b.
		for _, want := range []string{"start_1", "a", "cond", "b"} {
			if !IsDominator(dom, "b", want) {
				t.Errorf("dom(b) missing %s: %v", want, dom["b"])
			}
		}
		for _, unexpected := range []string{"c", "end_true", "orphan"} {
			if IsDominator(dom, "b", unexpected) {
				t.Errorf("dom(b) unexpectedly contains %s", unexpected)
			}
		}
		// end_true has a single incoming path via b.
		if !IsDominator(dom, "end_true", "b") {
			t.Errorf("dom(end_true) = %v, want b", dom["end_true"])
		}
		if IsDominator(dom, "end_true", "http_1_placeholder") {
			t.Error("unknown candidate should not dominate")
		}
		if !IsDominator(dom, "end_true", "b") || IsDominator(dom, "end_true", "c") {
			t.Errorf("dom(end_true) = %v", dom["end_true"])
		}
		if IsDominator(dom, "orphan", "start_1") {
			t.Error("unreachable node should have no dominator set")
		}
	})

	t.Run("diamond", func(t *testing.T) {
		t.Parallel()
		def := &definition.Definition{
			Nodes: []definition.Node{
				{ID: "s", Type: definition.NodeTypeStart},
				{ID: "a", Type: definition.NodeTypeLLM},
				{ID: "b", Type: definition.NodeTypeLLM},
				{ID: "m", Type: definition.NodeTypeLLM},
			},
			Edges: []definition.Edge{
				{ID: "e1", Source: "s", Target: "a"},
				{ID: "e2", Source: "s", Target: "b"},
				{ID: "e3", Source: "a", Target: "m"},
				{ID: "e4", Source: "b", Target: "m"},
			},
		}
		dom := Build(def).Dominators("s")
		if !IsDominator(dom, "m", "s") || !IsDominator(dom, "m", "m") {
			t.Errorf("dom(m) = %v, want s and m", dom["m"])
		}
		if IsDominator(dom, "m", "a") || IsDominator(dom, "m", "b") {
			t.Errorf("dom(m) = %v, should not contain a or b", dom["m"])
		}
	})

	t.Run("missing root", func(t *testing.T) {
		t.Parallel()
		if dom := Build(buildDef()).Dominators("missing"); dom != nil {
			t.Errorf("Dominators(missing) = %v, want nil", dom)
		}
	})
}

func TestBuildIgnoresDanglingEdges(t *testing.T) {
	t.Parallel()
	def := &definition.Definition{
		Nodes: []definition.Node{{ID: "a", Type: definition.NodeTypeLLM}},
		Edges: []definition.Edge{
			{ID: "e1", Source: "a", Target: "missing"},
			{ID: "e2", Source: "missing", Target: "a"},
		},
	}
	g := Build(def)
	if len(g.Out["a"]) != 0 || len(g.In["a"]) != 0 {
		t.Errorf("dangling edges included in graph: out=%v in=%v", g.Out["a"], g.In["a"])
	}
}
