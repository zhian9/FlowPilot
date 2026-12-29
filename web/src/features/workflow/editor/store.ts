/**
 * 编辑器状态（Zustand）。
 *
 * - nodes / edges 为画布编辑态的唯一来源（React Flow 受控模式）；
 * - 保存 / 校验时用 graphToDefinition 生成定义 JSON；
 * - validation 为归一化后的校验结果（节点 / 边 / 全局），节点与边组件按 id 读取高亮；
 * - 40902 冲突时进入 conflict 状态并停止自动保存，直到用户重新加载服务端草稿。
 */
import type {
  Connection,
  EdgeChangeset,
  NodeChangeset,
  XYPosition,
} from '@xyflow/react'
import { create } from 'zustand'

import type {
  RunDetail,
  RunLog,
  SaveDraftResult,
  ValidationError,
  ValidationResult,
  WorkflowDefinitionJson,
} from '@/api'
import type { RunConnectionState } from '@/features/execution/useRunStream'

import {
  checkNewConnection,
  createDefaultNodeConfig,
  createEdgeId,
  createEmptyValidation,
  createNodeId,
  definitionToGraph,
  getDefaultNodeName,
  graphToDefinition,
  normalizeValidation,
  type NodeType,
  type NormalizedValidation,
  type WorkflowDefinition,
  type WorkflowGraphEdge,
  type WorkflowGraphNode,
  type WorkflowNodeData,
} from '../definition'

export type EditorSaveState = 'idle' | 'saving' | 'error' | 'conflict'

export interface EditorState {
  nodes: WorkflowGraphNode[]
  edges: WorkflowGraphEdge[]
  selectedNodeId: string | null
  selectedEdgeId: string | null
  revision: number | null
  dirty: boolean
  /** 每次可见修改自增，用于判断保存期间是否又有新修改 */
  changeSeq: number
  saveState: EditorSaveState
  saveError: string | null
  conflictMessage: string | null
  validation: NormalizedValidation
  hasValidated: boolean

  // ---- 调试运行（由 useRunStream 的同步结果驱动，节点卡片读取其状态徽标）----
  debugRunId: number | null
  debugRun: RunDetail | null
  debugLogs: RunLog[]
  debugConnection: RunConnectionState
  debugError: string | null

  /** 从服务端草稿加载（或冲突后重新加载） */
  loadGraph: (definition: WorkflowDefinition, revision: number) => void
  reset: () => void

  onNodesChange: (changes: NodeChangeset<WorkflowGraphNode>) => void
  onEdgesChange: (changes: EdgeChangeset<WorkflowGraphEdge>) => void
  /** 尝试建立连接；成功返回 null，失败返回可展示的原因（不写边） */
  connect: (connection: Connection) => string | null
  addNode: (type: NodeType, position: XYPosition) => string
  updateNode: (
    id: string,
    patch: Partial<Pick<WorkflowNodeData, 'name' | 'timeoutMs' | 'retry' | 'config'>>,
  ) => void
  deleteNode: (id: string) => void
  deleteEdge: (id: string) => void
  selectNode: (id: string | null) => void
  selectEdge: (id: string | null) => void
  focusNode: (id: string) => void
  focusEdge: (id: string) => void

  beginSave: () => number | null
  saveSucceeded: (seqAtStart: number, result: SaveDraftResult) => void
  saveConflict: (message: string) => void
  saveFailed: (message: string, errors?: ValidationError[] | null) => void
  applyValidation: (result: ValidationResult) => void
  applyErrors: (errors: ValidationError[]) => void
  clearValidation: () => void
  startDebugRun: (runId: number) => void
  syncDebugStream: (snapshot: {
    run: RunDetail | null
    logs: RunLog[]
    connection: RunConnectionState
    error: string | null
  }) => void
  clearDebugRun: () => void
  toDefinition: () => WorkflowDefinition
  toDefinitionJson: () => WorkflowDefinitionJson
}

interface DirtyFields {
  dirty: boolean
  changeSeq: number
  saveState: EditorSaveState
}

/** 标记一次可见修改（冲突状态下保持 conflict，保存中保持 saving）。 */
function markDirty(state: EditorState): DirtyFields {
  return {
    dirty: true,
    changeSeq: state.changeSeq + 1,
    saveState: state.saveState === 'conflict' || state.saveState === 'saving' ? state.saveState : 'idle',
  }
}

function initialState() {
  return {
    nodes: [] as WorkflowGraphNode[],
    edges: [] as WorkflowGraphEdge[],
    selectedNodeId: null as string | null,
    selectedEdgeId: null as string | null,
    revision: null as number | null,
    dirty: false,
    changeSeq: 0,
    saveState: 'idle' as EditorSaveState,
    saveError: null as string | null,
    conflictMessage: null as string | null,
    validation: createEmptyValidation(),
    hasValidated: false,
    debugRunId: null as number | null,
    debugRun: null as RunDetail | null,
    debugLogs: [] as RunLog[],
    debugConnection: 'idle' as RunConnectionState,
    debugError: null as string | null,
  }
}

function graphNodesWithSelection(
  nodes: WorkflowGraphNode[],
  selectedId: string | null,
): WorkflowGraphNode[] {
  return nodes.map((node) => {
    const shouldSelect = node.id === selectedId
    return Boolean(node.selected) === shouldSelect ? node : { ...node, selected: shouldSelect }
  })
}

function graphEdgesWithSelection(
  edges: WorkflowGraphEdge[],
  selectedId: string | null,
): WorkflowGraphEdge[] {
  return edges.map((edge) => {
    const shouldSelect = edge.id === selectedId
    return Boolean(edge.selected) === shouldSelect ? edge : { ...edge, selected: shouldSelect }
  })
}

export const useEditorStore = create<EditorState>((set, get) => ({
  ...initialState(),

  loadGraph: (definition, revision) => {
    const graph = definitionToGraph(definition)
    set({
      ...initialState(),
      nodes: graph.nodes,
      edges: graph.edges,
      revision,
    })
  },

  reset: () => {
    set({ ...initialState() })
  },

  onNodesChange: (changes) => {
    const state = get()
    const nextNodes = changes.applyTo(state.nodes)
    const nextSelectedNodeId = nextNodes.find((node) => node.selected)?.id ?? null
    const nextSelectedEdgeId =
      nextSelectedNodeId !== null
        ? null
        : state.selectedEdgeId && state.edges.some((edge) => edge.id === state.selectedEdgeId)
          ? state.selectedEdgeId
          : null
    const structuralChange = changes
      .toArray()
      .some(
        (change) =>
          change.type === 'position' ||
          change.type === 'remove' ||
          change.type === 'add' ||
          change.type === 'replace',
      )
    if (structuralChange) {
      set({
        nodes: nextNodes,
        selectedNodeId: nextSelectedNodeId,
        selectedEdgeId: nextSelectedEdgeId,
        ...markDirty(state),
      })
    } else {
      set({
        nodes: nextNodes,
        selectedNodeId: nextSelectedNodeId,
        selectedEdgeId: nextSelectedEdgeId,
      })
    }
  },

  onEdgesChange: (changes) => {
    const state = get()
    const nextEdges = changes.applyTo(state.edges)
    const nextSelectedEdgeId = nextEdges.find((edge) => edge.selected)?.id ?? null
    const nextSelectedNodeId =
      nextSelectedEdgeId !== null
        ? null
        : state.selectedNodeId && state.nodes.some((node) => node.id === state.selectedNodeId)
          ? state.selectedNodeId
          : null
    const structuralChange = changes
      .toArray()
      .some(
        (change) =>
          change.type === 'remove' || change.type === 'add' || change.type === 'replace',
      )
    if (structuralChange) {
      set({
        edges: nextEdges,
        selectedNodeId: nextSelectedNodeId,
        selectedEdgeId: nextSelectedEdgeId,
        ...markDirty(state),
      })
    } else {
      set({
        edges: nextEdges,
        selectedNodeId: nextSelectedNodeId,
        selectedEdgeId: nextSelectedEdgeId,
      })
    }
  },

  connect: (connection) => {
    const state = get()
    const check = checkNewConnection(
      {
        source: connection.source,
        target: connection.target,
        sourceHandle: connection.sourceHandle ?? null,
        targetHandle: connection.targetHandle ?? null,
      },
      state.nodes.map((node) => ({
        id: node.id,
        type: node.data.kind === 'unknown' ? (node.data.originalType ?? 'unknown') : node.data.kind,
      })),
      state.edges.map((edge) => ({
        id: edge.id,
        source: edge.source,
        sourceHandle: edge.sourceHandle ?? null,
        target: edge.target,
      })),
    )
    if (!check.ok) {
      return check.message
    }

    const edgeId = createEdgeId(state.edges.map((edge) => edge.id))
    const newEdge: WorkflowGraphEdge = {
      id: edgeId,
      source: check.source,
      sourceHandle: check.sourceHandle,
      target: check.target,
      targetHandle: check.targetHandle,
      type: 'workflow',
    }
    set({
      edges: [...state.edges, newEdge],
      ...markDirty(state),
    })
    return null
  },

  addNode: (type, position) => {
    const state = get()
    const id = createNodeId(
      type,
      state.nodes.map((node) => node.id),
    )
    const newNode: WorkflowGraphNode = {
      id,
      type,
      position,
      selected: true,
      data: {
        kind: type,
        name: getDefaultNodeName(type),
        config: createDefaultNodeConfig(type),
      },
    }
    set({
      nodes: [...graphNodesWithSelection(state.nodes, null), newNode],
      edges: graphEdgesWithSelection(state.edges, null),
      selectedNodeId: id,
      selectedEdgeId: null,
      ...markDirty(state),
    })
    return id
  },

  updateNode: (id, patch) => {
    const state = get()
    let changed = false
    const nodes = state.nodes.map((node) => {
      if (node.id !== id) return node
      changed = true
      return { ...node, data: { ...node.data, ...patch } }
    })
    if (!changed) return
    set({ nodes, ...markDirty(state) })
  },

  deleteNode: (id) => {
    const state = get()
    if (!state.nodes.some((node) => node.id === id)) return
    set({
      nodes: state.nodes.filter((node) => node.id !== id),
      edges: state.edges.filter((edge) => edge.source !== id && edge.target !== id),
      selectedNodeId: state.selectedNodeId === id ? null : state.selectedNodeId,
      ...markDirty(state),
    })
  },

  deleteEdge: (id) => {
    const state = get()
    if (!state.edges.some((edge) => edge.id === id)) return
    set({
      edges: state.edges.filter((edge) => edge.id !== id),
      selectedEdgeId: state.selectedEdgeId === id ? null : state.selectedEdgeId,
      ...markDirty(state),
    })
  },

  selectNode: (id) => {
    const state = get()
    set({
      nodes: graphNodesWithSelection(state.nodes, id),
      edges: graphEdgesWithSelection(state.edges, null),
      selectedNodeId: id,
      selectedEdgeId: null,
    })
  },

  selectEdge: (id) => {
    const state = get()
    set({
      nodes: graphNodesWithSelection(state.nodes, null),
      edges: graphEdgesWithSelection(state.edges, id),
      selectedNodeId: null,
      selectedEdgeId: id,
    })
  },

  focusNode: (id) => {
    get().selectNode(id)
  },

  focusEdge: (id) => {
    get().selectEdge(id)
  },

  beginSave: () => {
    const state = get()
    if (state.revision === null || state.saveState === 'saving' || state.saveState === 'conflict') {
      return null
    }
    set({ saveState: 'saving', saveError: null })
    return state.changeSeq
  },

  saveSucceeded: (seqAtStart, result) => {
    const state = get()
    const definition = graphToDefinition(state.nodes, state.edges)
    set({
      revision: result.revision,
      saveState: 'idle',
      saveError: null,
      conflictMessage: null,
      dirty: state.changeSeq !== seqAtStart,
      validation: normalizeValidation(result.validation.errors, definition),
      hasValidated: true,
    })
  },

  saveConflict: (message) => {
    set({
      saveState: 'conflict',
      saveError: null,
      conflictMessage: message || '草稿已在其他地方被修改，请重新加载服务端草稿后再编辑',
      dirty: true,
    })
  },

  saveFailed: (message, errors) => {
    const state = get()
    if (errors && errors.length > 0) {
      const definition = graphToDefinition(state.nodes, state.edges)
      set({
        saveState: 'error',
        saveError: message,
        validation: normalizeValidation(errors, definition),
        hasValidated: true,
      })
    } else {
      set({ saveState: 'error', saveError: message })
    }
  },

  applyValidation: (result) => {
    const state = get()
    const definition = graphToDefinition(state.nodes, state.edges)
    set({
      validation: normalizeValidation(result.errors, definition),
      hasValidated: true,
    })
  },

  applyErrors: (errors) => {
    const state = get()
    const definition = graphToDefinition(state.nodes, state.edges)
    set({
      validation: normalizeValidation(errors, definition),
      hasValidated: true,
    })
  },

  clearValidation: () => {
    set({ validation: createEmptyValidation(), hasValidated: false })
  },

  startDebugRun: (runId) => {
    set({
      debugRunId: runId,
      debugRun: null,
      debugLogs: [],
      debugConnection: 'connecting',
      debugError: null,
    })
  },

  syncDebugStream: (snapshot) => {
    if (get().debugRunId === null) return
    set({
      debugRun: snapshot.run,
      debugLogs: snapshot.logs,
      debugConnection: snapshot.connection,
      debugError: snapshot.error,
    })
  },

  clearDebugRun: () => {
    set({
      debugRunId: null,
      debugRun: null,
      debugLogs: [],
      debugConnection: 'idle',
      debugError: null,
    })
  },

  toDefinition: () => {
    const state = get()
    return graphToDefinition(state.nodes, state.edges)
  },

  toDefinitionJson: () => {
    return get().toDefinition() as unknown as WorkflowDefinitionJson
  },
}))
