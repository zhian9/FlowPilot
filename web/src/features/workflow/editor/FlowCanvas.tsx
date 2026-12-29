import '@xyflow/react/dist/style.css'

import {
  Background,
  Controls,
  MiniMap,
  ReactFlow,
  useReactFlow,
  type Connection,
} from '@xyflow/react'
import { MousePointerClick } from 'lucide-react'
import type { DragEvent, RefObject } from 'react'
import { toast } from 'sonner'

import { NODE_TYPES, type NodeType } from '../definition'
import { NODE_DRAG_MIME } from './constants'
import { edgeTypes } from './edges/WorkflowEdgeView'
import { nodeTypes } from './nodes/WorkflowNodes'
import { useEditorStore } from './store'

function isNodeType(value: string): value is NodeType {
  return (NODE_TYPES as readonly string[]).includes(value)
}

// MiniMap 需要具体颜色值
const MINIMAP_COLORS: Record<string, string> = {
  start: '#10b981',
  end: '#64748b',
  llm: '#8b5cf6',
  condition: '#f59e0b',
  http: '#0ea5e9',
  knowledge: '#14b8a6',
  agent: '#d946ef',
  json_parse: '#84cc16',
  human_approval: '#f97316',
  code: '#ec4899',
  unknown: '#94a3b8',
}

function minimapNodeColor(node: { data?: unknown }): string {
  const data = node.data as { kind?: string } | undefined
  return MINIMAP_COLORS[data?.kind ?? 'unknown'] ?? '#94a3b8'
}

interface FlowCanvasProps {
  containerRef: RefObject<HTMLDivElement | null>
}

/** React Flow 画布：受控 nodes/edges、连线校验、拖拽创建节点。 */
export function FlowCanvas({ containerRef }: FlowCanvasProps) {
  const nodes = useEditorStore((state) => state.nodes)
  const edges = useEditorStore((state) => state.edges)
  const onNodesChange = useEditorStore((state) => state.onNodesChange)
  const onEdgesChange = useEditorStore((state) => state.onEdgesChange)
  const connect = useEditorStore((state) => state.connect)
  const addNode = useEditorStore((state) => state.addNode)
  const { screenToFlowPosition } = useReactFlow()

  const handleConnect = (connection: Connection) => {
    const error = connect(connection)
    if (error) {
      toast.error(error)
    }
  }

  const handleDragOver = (event: DragEvent<HTMLDivElement>) => {
    if (!event.dataTransfer.types.includes(NODE_DRAG_MIME)) return
    event.preventDefault()
    event.dataTransfer.dropEffect = 'move'
  }

  const handleDrop = (event: DragEvent<HTMLDivElement>) => {
    const rawType = event.dataTransfer.getData(NODE_DRAG_MIME)
    if (!rawType || !isNodeType(rawType)) return
    event.preventDefault()
    const position = screenToFlowPosition({ x: event.clientX, y: event.clientY })
    addNode(rawType, position)
  }

  return (
    <div
      ref={containerRef}
      className="relative h-full w-full"
      onDragOver={handleDragOver}
      onDrop={handleDrop}
      data-testid="workflow-canvas"
    >
      <ReactFlow
        nodes={nodes}
        edges={edges}
        nodeTypes={nodeTypes}
        edgeTypes={edgeTypes}
        onNodesChange={onNodesChange}
        onEdgesChange={onEdgesChange}
        onConnect={handleConnect}
        fitView
        fitViewOptions={{ padding: 0.25, maxZoom: 1 }}
        minZoom={0.3}
        maxZoom={2}
        deleteKeyCode={['Backspace', 'Delete']}
        nodesDraggable
        nodesConnectable
        elementsSelectable
      >
        <Background gap={20} size={1} color="hsl(var(--border))" />
        <Controls />
        <MiniMap
          pannable
          zoomable
          nodeColor={minimapNodeColor}
          maskColor="hsl(var(--muted) / 0.6)"
          className="!bg-background"
        />
      </ReactFlow>

      {nodes.length === 0 ? (
        <div className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center">
          <div className="flex items-center gap-2 rounded-md border border-dashed bg-background/90 px-4 py-3 text-sm text-muted-foreground shadow-sm">
            <MousePointerClick className="h-4 w-4" />
            从左侧节点面板点击或拖入节点，开始编排工作流
          </div>
        </div>
      ) : null}
    </div>
  )
}
