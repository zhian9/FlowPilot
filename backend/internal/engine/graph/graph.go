// Package graph provides pure graph algorithms over workflow definitions
// (topological order, reachability, ancestors, condition ancestors and
// handle derivation). It is shared by the validator and, in later phases,
// the scheduler.
package graph

import (
	"sort"

	"github.com/flowpilot/flowpilot/backend/internal/engine/definition"
)

// Graph is an indexed view of a definition.
type Graph struct {
	// Nodes maps node ID to the first node with that ID.
	Nodes map[string]*definition.Node
	Out   map[string][]*definition.Edge
	In    map[string][]*definition.Edge
}

// Build indexes def. Edges whose source or target does not exist are ignored
// here (the validator reports them separately). Duplicate node IDs keep the
// first occurrence.
func Build(def *definition.Definition) *Graph {
	g := &Graph{
		Nodes: make(map[string]*definition.Node),
		Out:   make(map[string][]*definition.Edge),
		In:    make(map[string][]*definition.Edge),
	}
	for i := range def.Nodes {
		n := &def.Nodes[i]
		if _, exists := g.Nodes[n.ID]; exists {
			continue
		}
		g.Nodes[n.ID] = n
	}
	for i := range def.Edges {
		e := &def.Edges[i]
		if _, ok := g.Nodes[e.Source]; !ok {
			continue
		}
		if _, ok := g.Nodes[e.Target]; !ok {
			continue
		}
		g.Out[e.Source] = append(g.Out[e.Source], e)
		g.In[e.Target] = append(g.In[e.Target], e)
	}
	return g
}

// SortedNodeIDs returns all node IDs in lexicographic order.
func (g *Graph) SortedNodeIDs() []string {
	ids := make([]string, 0, len(g.Nodes))
	for id := range g.Nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (g *Graph) sortedNeighbors(edges []*definition.Edge, target bool) []string {
	seen := make(map[string]struct{}, len(edges))
	out := make([]string, 0, len(edges))
	for _, e := range edges {
		id := e.Source
		if target {
			id = e.Target
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// TopoSort returns a deterministic topological order and true when the graph
// is acyclic. It returns nil and false when a cycle exists.
func (g *Graph) TopoSort() ([]string, bool) {
	indegree := make(map[string]int, len(g.Nodes))
	for id := range g.Nodes {
		indegree[id] = 0
	}
	for id := range g.Nodes {
		for _, target := range g.sortedNeighbors(g.Out[id], true) {
			indegree[target]++
		}
	}
	ready := make([]string, 0)
	for id, deg := range indegree {
		if deg == 0 {
			ready = append(ready, id)
		}
	}
	sort.Strings(ready)
	order := make([]string, 0, len(g.Nodes))
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		order = append(order, id)
		for _, target := range g.sortedNeighbors(g.Out[id], true) {
			indegree[target]--
			if indegree[target] == 0 {
				ready = append(ready, target)
				sort.Strings(ready)
			}
		}
	}
	if len(order) != len(g.Nodes) {
		return nil, false
	}
	return order, true
}

// FindCycle returns one directed cycle as a node ID path whose first and last
// elements are equal (for example [a, b, a]), or nil when the graph is acyclic.
func (g *Graph) FindCycle() []string {
	const (
		unvisited = 0
		visiting  = 1
		done      = 2
	)
	state := make(map[string]int, len(g.Nodes))
	stack := make([]string, 0, len(g.Nodes))
	pos := make(map[string]int, len(g.Nodes))
	var cycle []string

	var dfs func(id string) bool
	dfs = func(id string) bool {
		state[id] = visiting
		pos[id] = len(stack)
		stack = append(stack, id)
		for _, next := range g.sortedNeighbors(g.Out[id], true) {
			switch state[next] {
			case visiting:
				start := pos[next]
				cycle = append(cycle, stack[start:]...)
				cycle = append(cycle, next)
				return true
			case unvisited:
				if dfs(next) {
					return true
				}
			}
		}
		stack = stack[:len(stack)-1]
		delete(pos, id)
		state[id] = done
		return false
	}

	for _, id := range g.SortedNodeIDs() {
		if state[id] == unvisited {
			if dfs(id) {
				return cycle
			}
		}
	}
	return nil
}

// Reachable returns all nodes reachable from start (including start itself).
func (g *Graph) Reachable(start string) map[string]bool {
	visited := make(map[string]bool)
	if _, ok := g.Nodes[start]; !ok {
		return visited
	}
	queue := []string{start}
	visited[start] = true
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, next := range g.sortedNeighbors(g.Out[id], true) {
			if !visited[next] {
				visited[next] = true
				queue = append(queue, next)
			}
		}
	}
	return visited
}

// ReachableFromTypes returns the union of nodes reachable from all nodes of
// the given node type (for example all start nodes).
func (g *Graph) ReachableFromTypes(nodeType string) map[string]bool {
	visited := make(map[string]bool)
	queue := make([]string, 0)
	for id, n := range g.Nodes {
		if n.Type == nodeType {
			visited[id] = true
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, next := range g.sortedNeighbors(g.Out[id], true) {
			if !visited[next] {
				visited[next] = true
				queue = append(queue, next)
			}
		}
	}
	return visited
}

// Ancestors returns all strict ancestors of nodeID (not including nodeID).
func (g *Graph) Ancestors(nodeID string) map[string]bool {
	visited := make(map[string]bool)
	if _, ok := g.Nodes[nodeID]; !ok {
		return visited
	}
	queue := make([]string, 0)
	for _, prev := range g.sortedNeighbors(g.In[nodeID], false) {
		if prev != nodeID && !visited[prev] {
			visited[prev] = true
			queue = append(queue, prev)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, prev := range g.sortedNeighbors(g.In[id], false) {
			if prev != nodeID && !visited[prev] {
				visited[prev] = true
				queue = append(queue, prev)
			}
		}
	}
	return visited
}

// IsAncestor reports whether ancestor is a strict ancestor of nodeID.
func (g *Graph) IsAncestor(ancestor, nodeID string) bool {
	if ancestor == nodeID {
		return false
	}
	return g.Ancestors(nodeID)[ancestor]
}

// Dominators computes the dominator sets for every node reachable from root:
// dom(root) = {root}; for every other reachable node n,
// dom(n) = {n} ∪ (intersection of dom(p) for all predecessors p of n).
// The result maps node ID -> set of dominating node IDs. Nodes not reachable
// from root are absent. It returns nil when root does not exist.
func (g *Graph) Dominators(root string) map[string]map[string]bool {
	if _, ok := g.Nodes[root]; !ok {
		return nil
	}
	reach := g.Reachable(root)
	all := make(map[string]struct{}, len(reach))
	for id := range reach {
		all[id] = struct{}{}
	}

	dom := make(map[string]map[string]bool, len(reach))
	for id := range reach {
		if id == root {
			dom[id] = map[string]bool{root: true}
			continue
		}
		set := make(map[string]bool, len(all))
		for candidate := range all {
			set[candidate] = true
		}
		dom[id] = set
	}

	ids := make([]string, 0, len(reach))
	for id := range reach {
		if id != root {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	for {
		changed := false
		for _, id := range ids {
			next := map[string]bool{id: true}
			preds := g.sortedNeighbors(g.In[id], false)
			hasPred := false
			var intersection map[string]bool
			for _, p := range preds {
				pDom, ok := dom[p]
				if !ok {
					continue
				}
				if !hasPred {
					intersection = make(map[string]bool, len(pDom))
					for k := range pDom {
						intersection[k] = true
					}
					hasPred = true
				} else {
					for k := range intersection {
						if !pDom[k] {
							delete(intersection, k)
						}
					}
				}
			}
			if hasPred {
				for k := range intersection {
					next[k] = true
				}
			}
			if len(next) != len(dom[id]) {
				changed = true
				dom[id] = next
				continue
			}
			for k := range next {
				if !dom[id][k] {
					changed = true
					dom[id] = next
					break
				}
			}
		}
		if !changed {
			break
		}
	}
	return dom
}

// IsDominator reports whether candidate dominates nodeID using the dominator
// sets returned by Dominators.
func IsDominator(dom map[string]map[string]bool, nodeID, candidate string) bool {
	set, ok := dom[nodeID]
	if !ok {
		return false
	}
	return set[candidate]
}

// HasConditionAncestor reports whether any strict ancestor of nodeID is a
// condition node.
func (g *Graph) HasConditionAncestor(nodeID string) bool {
	for id := range g.Ancestors(nodeID) {
		if n, ok := g.Nodes[id]; ok && n.IsCondition() {
			return true
		}
	}
	return false
}

// AlwaysExecutes reports whether nodeID is guaranteed to execute whenever it
// is reached: it exists and has no condition ancestor.
func (g *Graph) AlwaysExecutes(nodeID string) bool {
	if _, ok := g.Nodes[nodeID]; !ok {
		return false
	}
	return !g.HasConditionAncestor(nodeID)
}

// CanReachEnd returns the set of nodes from which at least one end node is
// reachable (end nodes themselves are included).
func (g *Graph) CanReachEnd() map[string]bool {
	canReach := make(map[string]bool)
	queue := make([]string, 0)
	for id, n := range g.Nodes {
		if n.Type == definition.NodeTypeEnd {
			canReach[id] = true
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, prev := range g.sortedNeighbors(g.In[id], false) {
			if !canReach[prev] {
				canReach[prev] = true
				queue = append(queue, prev)
			}
		}
	}
	return canReach
}

// OutgoingHandles returns the source handles a node can emit: "true"/"false"
// for condition nodes, "out" for other executable nodes, and nil for end
// nodes (which may not have outgoing edges).
func OutgoingHandles(n *definition.Node) []string {
	if n == nil {
		return nil
	}
	switch n.Type {
	case definition.NodeTypeCondition:
		return []string{"true", "false"}
	case definition.NodeTypeEnd:
		return nil
	default:
		return []string{"out"}
	}
}

// IsValidSourceHandle reports whether handle is valid for the node type.
func IsValidSourceHandle(n *definition.Node, handle string) bool {
	if n == nil {
		return false
	}
	for _, h := range OutgoingHandles(n) {
		if h == handle {
			return true
		}
	}
	return false
}
