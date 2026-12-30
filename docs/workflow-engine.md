# 04 工作流数据结构设计

本文档定义：工作流定义 JSON（画布、节点、边）、节点（第一版 6 种，第二版新增 `agent`、`json_parse`、`human_approval`、`code`）的配置与输出、模板与条件表达式、校验规则、执行语义、运行时错误码。它是后端 `engine/` 与 Web 编辑器的共同契约。

## 1. 设计原则

1. **一份定义同时服务画布与引擎**：React Flow 需要的 `nodes[].position` 与引擎需要的 `nodes[].config / edges[]` 放在同一个 JSON 里；引擎忽略 `position` 和 `name` 等展示字段。
2. **显式、可校验、可序列化**：不使用通用脚本语言（禁止 eval、JS 表达式、任意函数调用），模板与条件都是受限 DSL，可静态校验、可安全求值。详见 ADR-0006。
3. **类型化节点配置**：每种节点有固定字段集合，未知字段在校验时报 `INVALID_CONFIG`（防拼写错误导致配置被静默忽略）。
4. **YAGNI**：第一版定义 6 种节点；第二版新增 `agent`（4.7）、`json_parse`（4.8）、`human_approval`（4.9）与受限的 `code`（4.10）。未定义的节点类型仍由校验器以 `UNKNOWN_NODE_TYPE` 拒绝。

## 2. 顶层结构

```json
{
  "schemaVersion": 1,
  "nodes": [ /* Node[]，1～100 个 */ ],
  "edges": [ /* Edge[]，0～200 条 */ ]
}
```

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| schemaVersion | integer | 是 | 固定为 `1`；其他值 → `SCHEMA_INVALID` |
| nodes | array | 是 | 节点列表 |
| edges | array | 是 | 边列表 |

定义总大小 ≤ 512KB（按 UTF-8 JSON 字节数）。

## 3. 节点通用结构

```json
{
  "id": "llm_1",
  "type": "llm",
  "name": "生成回答",
  "position": { "x": 420, "y": 120 },
  "timeoutMs": 60000,
  "retry": { "maxAttempts": 2, "backoffMs": 500 },
  "config": { }
}
```

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| id | string | 是 | 唯一节点 ID。规则：`^[a-zA-Z][a-zA-Z0-9_]{0,31}$`，且不能是保留字 `run`、`sys`。React Flow 生成的 ID 可直接使用（如 `llm_a1b2`） |
| type | string | 是 | `start` / `end` / `llm` / `condition` / `http` / `knowledge` / `agent`（第二版）/ `json_parse`（第二版）/ `human_approval`（第二版）/ `code`（第二版） |
| name | string | 否 | 显示名，1～50 字符；缺省时后端/前端按类型给默认名（如"大语言模型"）。仅用于展示与日志 |
| position | object | 否 | `{x: number, y: number}`，缺省 `{0,0}`；仅编辑器使用 |
| timeoutMs | integer | 否 | 节点超时，范围 1000～300000；缺省取类型默认值（见下表） |
| retry | object | 否 | `{maxAttempts: 1..3, backoffMs: 100..5000}`，缺省 `{1, 500}`；仅 `llm` / `http` / `knowledge` / `agent` 生效，其他类型校验报 `INVALID_CONFIG` |
| config | object | 是 | 节点类型专属配置，见第 4 节 |

各类型默认超时：`start` 5000ms，`end` 5000ms，`condition` 5000ms，`http` 30000ms，`llm` 120000ms，`knowledge` 30000ms，`agent` 180000ms，`json_parse` 5000ms，`human_approval` 300000ms，`code` 5000ms。

重试策略：第 n 次重试（n 从 1 开始）前等待 `backoffMs * 2^(n-1)` 毫秒；只有执行器标记为可重试的错误才重试（见 7.3）。

## 4. 各节点类型

配置字段若标注"模板"，表示字符串中可使用 `{{ ... }}` 引用（见第 5 节），求值发生在节点执行时。

### 4.1 start — 开始节点

```json
{
  "id": "start_1",
  "type": "start",
  "name": "开始",
  "config": {
    "inputs": [
      { "name": "question", "type": "string", "required": true, "description": "用户的问题" },
      { "name": "orderId", "type": "string", "required": false, "default": "", "description": "订单号（可选）" }
    ]
  }
}
```

| 字段 | 说明 |
| --- | --- |
| inputs | 数组，0～20 项（第一版要求 ≥1 项，便于小程序生成表单） |
| inputs[].name | `^[a-zA-Z_][a-zA-Z0-9_]{0,31}$`，节点内唯一 |
| inputs[].type | `string` / `number` / `boolean` / `object` / `array` |
| inputs[].required | boolean，默认 `false` |
| inputs[].default | 可选；`required=true` 时不允许提供非 null 的 `default`；提供时类型必须匹配 |
| inputs[].description | 0～200 字符，作为表单提示 |

- 输入校验（运行创建时）：必填缺失 → 40001；类型不匹配 → 40001（number 不接受字符串，boolean 不接受字符串，object 必须是 JSON 对象，array 必须是 JSON 数组）；可选且未提供时取 `default`，无 `default` 则为 `null`。
- 边的 handle：无入边；唯一出边 handle `out`。
- 节点输出：校验并补默认后的输入对象（即整个输入对象的浅拷贝，键为 `inputs[].name`）。
- 节点运行记录的 `input` 为原始运行输入，`output` 为校验后的输入对象。

### 4.2 end — 结束节点

```json
{
  "id": "end_1",
  "type": "end",
  "name": "结束",
  "config": {
    "outputs": [
      { "name": "answer", "value": "{{ llm_1.text }}" }
    ]
  }
}
```

| 字段 | 说明 |
| --- | --- |
| outputs | 数组，1～20 项 |
| outputs[].name | 同 start 的命名规则，唯一 |
| outputs[].value | 模板（字符串）。整串为单个引用时保留原始类型；否则结果为字符串 |

- 边的 handle：唯一入边 handle `in`；无出边。
- 节点输出 = `{name: 求值结果}`，该对象同时作为运行的 `output`。
- 第一版允许 1～10 个 `end` 节点：条件分支的两个子图各自连到不同的 `end`；运行输出取第一个成功执行的 `end`（按 `end.id` 字典序最小者），详见 7.2。

### 4.3 llm — 大语言模型节点

```json
{
  "id": "llm_1",
  "type": "llm",
  "name": "生成回答",
  "timeoutMs": 60000,
  "retry": { "maxAttempts": 2, "backoffMs": 1000 },
  "config": {
    "modelConfigId": 3,
    "systemPrompt": "你是一名售后客服，只根据提供的资料回答。",
    "userPrompt": "资料：\n{{ kb_1.context }}\n\n问题：{{ start.question }}",
    "temperature": 0.7,
    "maxTokens": 1024
  }
}
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| modelConfigId | 是 | 引用当前用户的 `model_configs.id`，且 `kind=chat` |
| systemPrompt | 否 | 系统提示词，模板，≤ 8000 字符 |
| userPrompt | 是 | 用户提示词，模板，≤ 8000 字符 |
| temperature | 否 | 0～2，默认 0.7 |
| maxTokens | 否 | 1～8192，默认 1024 |

- 节点运行 `input`（求值后）：`{modelConfigId, systemPrompt, userPrompt, temperature, maxTokens}`。
- 节点输出：`{"text": "<模型返回的文本>"}`。
- 若 `modelConfigId` 在运行执行时已被删除或不属于该用户：节点失败 `MODEL_CONFIG_NOT_FOUND`（不可重试）。校验接口在发布时会检查引用存在性。
- 可重试错误：网络错误、超时、上游 429 / 5xx。

### 4.4 condition — 条件判断节点

```json
{
  "id": "cond_1",
  "type": "condition",
  "name": "是否订单问题",
  "config": {
    "expression": {
      "type": "group",
      "logic": "and",
      "conditions": [
        { "type": "condition", "left": "{{ llm_1.text }}", "operator": "contains", "right": "订单" }
      ]
    }
  }
}
```

| 字段 | 说明 |
| --- | --- |
| expression | 根节点必须是 `type=group` 的组合条件（见第 6 节） |

- 节点运行 `input`：`{expression: <左右值均已求值的表达式树>}`。
- 节点输出：`{"result": true}` 或 `{"result": false}`。
- 出边 handle：`true` 与 `false`，**必须各有一条**（校验规则 `INVALID_HANDLE`）；命中分支的边 `fired`，另一条 `skipped`。
- 不可重试（`retry` 字段不被允许）。

### 4.5 http — HTTP 请求节点

```json
{
  "id": "http_1",
  "type": "http",
  "name": "查询订单",
  "config": {
    "method": "GET",
    "url": "https://api.example.com/orders/{{ start.orderId }}",
    "headers": [
      { "key": "Authorization", "value": "Bearer {{ start.token }}" }
    ],
    "query": [
      { "key": "detail", "value": "true" }
    ],
    "bodyType": "none",
    "body": null,
    "failOnHttpError": true
  }
}
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| method | 是 | `GET` / `POST` / `PUT` / `PATCH` / `DELETE` |
| url | 是 | 模板字符串，必须为 `http://` 或 `https://` |
| headers | 否 | 最多 20 项，`{key, value}`；`key` 为静态字符串（1～100 字符，不能是 `Host`、`Content-Length`），`value` 为模板 |
| query | 否 | 最多 20 项，`{key, value}`；`key` 静态，`value` 模板；值为 `null` 时忽略该参数 |
| bodyType | 否 | `none`（默认）/ `json` / `text` / `form` |
| body | 否 | `bodyType=none` 时必须为空；`json`：任意 JSON 值，其字符串叶子为模板；`text`：模板字符串；`form`：`{key, value}` 数组（同 query） |
| failOnHttpError | 否 | 默认 `true`。为 `true` 时，状态码 ≥ 400 视为节点失败（`HTTP_REQUEST_FAILED`），429/5xx 可重试；为 `false` 时任何状态码都正常返回输出，由下游 `condition` 自行判断 |

- 节点运行 `input`（求值后）：`{method, url, headers, query, body}`。
- 节点输出：

```json
{
  "statusCode": 200,
  "headers": { "content-type": "application/json; charset=utf-8" },
  "body": { "data": { "status": "shipped" } },
  "truncated": false
}
```

  - `headers` 键统一小写，仅保留首个同名值。
  - `body`：若响应 `Content-Type` 含 `json` 且解析成功，则为解析后的 JSON 值；否则为字符串。响应体超过 1MB 时只保留前 1MB 并置 `truncated=true`（此时 `body` 一律为字符串，不再是解析后的 JSON）。
- 安全约束（运行时强制，见 architecture.md第 9 节）：拒绝访问回环/私网/链路本地/元数据等地址（`SSRF_BLOCKED`，不可重试）；最多 3 次重定向且每次重新校验；不携带任何隐式凭证；连接超时 5s。
- 可重试错误：网络错误、超时、`failOnHttpError=true` 时的 429/5xx。

### 4.6 knowledge — 知识库检索节点

```json
{
  "id": "kb_1",
  "type": "knowledge",
  "name": "检索售后政策",
  "config": {
    "knowledgeBaseId": 1,
    "query": "{{ start.question }}",
    "topK": 4,
    "scoreThreshold": 0
  }
}
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| knowledgeBaseId | 是 | 当前用户的 `knowledge_bases.id` |
| query | 是 | 检索查询文本，模板，求值后不能为空串 |
| topK | 否 | 1～10，默认 4 |
| scoreThreshold | 否 | 0～1，默认 0（不过滤）；低于阈值的片段不返回 |

- 节点运行 `input`（求值后）：`{knowledgeBaseId, query, topK, scoreThreshold}`。
- 节点输出：

```json
{
  "chunks": [
    { "chunkId": 101, "documentId": 5, "documentName": "refund-policy", "chunkIndex": 3, "content": "……", "score": 0.83 }
  ],
  "context": "[1] (来源: refund-policy#3)\n……\n\n[2] (来源: refund-policy#1)\n……"
}
```

  - `chunks` 按 `score` 降序，最多 `topK` 条；无命中时为 `[]`。
  - `context` 的拼接格式固定为 `[{i}] (来源: {documentName}#{chunkIndex})\n{content}`，条目间以 `\n\n` 分隔；总长度超过 8000 字符时截断，并在末尾追加 `\n...(已截断)`。
- 知识库不存在（已删除）或 embedding 配置缺失：`KNOWLEDGE_BASE_NOT_FOUND`（不可重试）；Qdrant/Embedding 网络错误：`KNOWLEDGE_RETRIEVE_FAILED`（可重试）。

### 4.7 agent — Agent 自主工具调用节点（第二版）

```json
{
  "id": "agent_1",
  "type": "agent",
  "name": "订单助手",
  "timeoutMs": 180000,
  "retry": { "maxAttempts": 2, "backoffMs": 1000 },
  "config": {
    "modelConfigId": 3,
    "systemPrompt": "你是订单助手，需要时调用提供的工具。",
    "userPrompt": "{{ start.question }}",
    "temperature": 0.3,
    "maxTokens": 1024,
    "maxIterations": 5,
    "tools": [
      {
        "type": "knowledge",
        "name": "search_policy",
        "description": "检索售后政策知识库",
        "knowledgeBaseId": 1,
        "topK": 4,
        "scoreThreshold": 0
      },
      {
        "type": "http",
        "name": "query_order",
        "description": "按订单号查询订单接口",
        "method": "GET",
        "url": "https://api.example.com/orders",
        "headers": [],
        "query": [{ "key": "orderId", "value": "{{ start.orderId }}" }],
        "bodyType": "none",
        "body": null,
        "failOnHttpError": true
      }
    ]
  }
}
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| modelConfigId | 是 | 引用当前用户的 `model_configs.id`，且 `kind=chat`；上游模型需支持 OpenAI 兼容 Tool Calling（不支持时按 `LLM_CALL_FAILED` 失败） |
| systemPrompt | 否 | 系统提示词，模板，≤ 8000 字符 |
| userPrompt | 是 | 用户提示词，模板，≤ 8000 字符 |
| temperature | 否 | 0～2，默认 0.7（每次模型调用） |
| maxTokens | 否 | 1～8192，默认 1024（每次模型调用） |
| maxIterations | 否 | 1～10，默认 5：最多调用模型的轮数 |
| tools | 否 | 0～5 项，缺省 `[]`；工具 `name` 在节点内唯一 |

`tools[]` 通用字段：

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| name | 是 | `^[a-zA-Z_][a-zA-Z0-9_]{0,31}$`，模型可见的工具函数名，节点内唯一 |
| description | 是 | 1～200 字符，提供给模型的工具描述 |
| type | 是 | `knowledge` / `http` |

**knowledge 工具**

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| knowledgeBaseId | 是 | 当前用户的 `knowledge_bases.id` |
| topK | 否 | 1～10，默认 4 |
| scoreThreshold | 否 | 0～1，默认 0 |

- 暴露给模型的参数 schema：`{"type":"object","properties":{"query":{"type":"string","description":"检索查询文本"},"topK":{"type":"integer","minimum":1,"maximum":10}},"required":["query"]}`；`topK` 缺省取配置值。
- 工具执行与 `knowledge` 节点相同（同 embedding 配置、Qdrant 检索、ctx 传递、context 截断 8000 字符）；成功结果为 JSON 字符串 `{"chunks":[...],"context":"..."}`。
- 知识库/embedding 配置不可用返回 `{"error":{"code":"KNOWLEDGE_BASE_NOT_FOUND","message":"..."}}`，检索失败返回 `{"error":{"code":"KNOWLEDGE_RETRIEVE_FAILED","message":"..."}}`（作为工具结果交回模型，节点本身不因此失败）。

**http 工具**

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| method / url / headers / query / bodyType / body / failOnHttpError | 同 4.5 http 节点 | 校验规则、模板规则、字段范围与 4.5 完全一致；`url` / `headers` / `query` / `body` 中的模板在节点执行开始时求值一次，所有轮次共用同一配置 |

- 暴露给模型的参数 schema：`{"type":"object","properties":{"query":{"type":"object","additionalProperties":{"type":"string"},"description":"附加查询参数"},"body":{},"required":[]}}`。
- `query`：键值对与配置求值后的 query 合并，同名键以模型提供的值为准；值转为字符串，`null` 忽略；合并后总数 > 20 返回参数错误工具结果。
- `body`：`bodyType=none` 时不允许提供；`json` 时为任意 JSON 值；`text` 时为字符串；`form` 时为 `string -> string` 对象；违反返回参数错误工具结果。模型提供的 `query` / `body` 字符串**不做模板求值**，按字面量使用。
- `url` 与 `headers` 只能来自节点配置，模型不能覆盖；运行时仍强制 SSRF 校验、最多 3 次重定向且每次重新校验、响应体 1MB 截断（与 4.5 相同）。
- 成功结果为 JSON 字符串 `{"statusCode":...,"headers":...,"body":...,"truncated":...}`；请求失败、SSRF 拦截或 `failOnHttpError=true` 且状态码 ≥ 400 时返回 `{"error":{"code":"HTTP_REQUEST_FAILED"|"SSRF_BLOCKED","message":"..."}}`（作为工具结果交回模型，节点本身不因此失败）。

- 边的 handle：入边 `in`，出边 `out`。
- 节点运行 `input`（求值后）：`{modelConfigId, systemPrompt, userPrompt, temperature, maxTokens, maxIterations, tools: [已求值后的工具配置]}`（可能较大，落库按 64KB 截断）。
- 节点输出：`{"text": "<最终文本>", "iterations": <模型调用轮数>, "toolCallCount": <已执行的工具调用总次数>}`。
- 执行语义：
  1. 解析模型配置（归属 + `kind=chat`）；缺失/不属于当前用户 → `MODEL_CONFIG_NOT_FOUND`（不可重试）。
  2. 循环最多 `maxIterations` 轮：用 `systemPrompt`（非空时）、`userPrompt` 与工具 schema 调用 chat model。若响应不含 tool calls → 以响应文本作为最终文本成功结束（`iterations` 为已调用轮数）。若含 tool calls：若当前已是第 `maxIterations` 轮，**不执行**这些工具调用，直接失败 `AGENT_MAX_ITERATIONS`（不可重试）；否则按返回顺序逐个执行工具调用，将 assistant 消息（含 tool calls）与每个工具结果（`role=tool`，对应 `tool_call_id`，内容为上述 JSON 字符串）追加到消息序列后进入下一轮。
  3. 未知工具名或工具参数非法：返回 `{"error":{"code":"TOOL_NOT_FOUND"|"TOOL_INVALID_ARGUMENTS","message":"..."}}` 工具结果，继续循环；不写入 `node_runs.error_code`。
  4. 模型调用失败：`LLM_CALL_FAILED`，可重试判定同 `llm` 节点（网络/超时/429/5xx 可重试；400/401/403 不可重试）；`MODEL_CONFIG_NOT_FOUND` / `AGENT_MAX_ITERATIONS` 不可重试。
  5. 节点重试会从第一轮重新执行整个 Agent 循环；HTTP 工具可能被重复调用（至少一次语义）。
  6. 日志：每轮模型调用写 `info`（`Agent 第 n 轮模型调用完成`，字段 `iteration/promptTokens/completionTokens/toolCallCount`）；每次工具调用写 `info` 或 `warn`（`Agent 工具调用完成` / `Agent 工具调用失败`，字段 `iteration/tool/toolType/durationMs/errorCode?`）；不得记录 API Key、Authorization 头或完整请求体。
  7. 整个节点受 `context.Context` 与节点超时控制；取消/超时语义与 `llm` 节点一致。

### 4.8 json_parse — JSON 解析与字段提取节点（第二版）

```json
{
  "id": "json_1",
  "type": "json_parse",
  "name": "解析意图",
  "config": {
    "input": "{{ llm_1.text }}",
    "path": "intent"
  }
}
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| input | 是 | 模板字符串，≤ 2000 字符；求值结果必须为字符串，否则节点失败 `JSON_PARSE_FAILED` |
| path | 否 | 静态路径字符串（非模板），≤ 200 字符，格式 `^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*|\[\d+\])*$`；缺省或空串表示取整个 JSON 文档。对象键仅支持字母/数字/下划线，数组下标为非负整数 |

- 边的 handle：入边 `in`，出边 `out`。
- 节点运行 `input`（求值后）：`{input: "<模板求值后的字符串>", path: "<path>"}`（超过 64KB 按截断规则落库）。
- 节点输出：`{"value": <提取到的任意 JSON 值>}`；提取到的值可以是 string / number / boolean / null / object / array，下游模板可用 `{{ json_1.value }}` 取原始类型，或用 `{{ json_1.value.field[0] }}` 继续取子字段。
- 执行语义：
  1. 求值 `input` 模板；若结果不是 string → `JSON_PARSE_FAILED`（不可重试）。
  2. 按 RFC 8259 解析 JSON（空串、非法 JSON → `JSON_PARSE_FAILED`，不可重试）；数值按 JSON number 解析。
  3. `path` 为空时输出整个解析结果；否则按 `.` 取对象键、`[n]` 取数组下标；当前值不是对象/数组、键不存在或下标越界 → `JSON_PATH_NOT_FOUND`（不可重试）。
- 可重试配置：不支持（与 `condition`/`start`/`end` 相同，`retry` 字段报 `INVALID_CONFIG`）；默认超时 5000ms。
- 节点不产生额外业务日志（生命周期日志由调度器输出）。

### 4.9 human_approval — 人工审批节点（第二版）

```json
{
  "id": "approval_1",
  "type": "human_approval",
  "name": "人工确认",
  "timeoutMs": 300000,
  "config": {
    "title": "确认执行退款操作",
    "description": "用户问题：{{ start_1.question }}\n模型建议：{{ llm_1.text }}"
  }
}
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| title | 是 | 审批标题，模板字符串，≤ 200 字符；求值并转字符串后去空白不能为空，否则节点失败 `NODE_EXECUTION_FAILED`（不可重试） |
| description | 否 | 审批说明，模板字符串，≤ 2000 字符，默认空串 |

- 边的 handle：入边 `in`，出边 `out`。
- 节点运行 `input`（求值后）：`{title, description}`。
- 审批人：**运行触发者**（`workflow_runs.triggered_by`）；工作流所有者若未触发该运行，只能查看运行记录，不能审批。
- 审批记录：节点开始执行时按 `(run_id, node_id)` 唯一创建/复用 `node_approvals` 记录（`docs/database.md` 2.12），初始状态 `pending`，展示 `title` / `description`。若同 `(run_id, node_id)` 已有 `approved` / `rejected` 记录（崩溃恢复后重跑），直接沿用已有决定；若为 `canceled`，重新置为 `pending` 并等待。
- 等待语义：
  1. 节点在 `Execute` 内等待审批决定（执行器向审批协调器查询/等待，最多阻塞到节点超时），期间节点状态保持 `running`，运行状态保持 `running`。
  2. 审批通过（`approved`）→ 节点成功，输出 `{"approved": true, "comment": "<审批意见，可为空>"}`。
  3. 审批拒绝（`rejected`）→ 节点失败 `APPROVAL_REJECTED`（不可重试），错误消息为 `人工审批被拒绝`（有意见时为 `人工审批被拒绝：<comment>`），随后按快速失败语义终止运行。
  4. 节点超时（默认 300000ms，受通用 `timeoutMs` 1000～300000 约束）→ 按通用超时语义失败 `NODE_TIMEOUT`；节点 context 被取消（用户取消/运行超时/并行节点失败）→ 节点 `canceled`。等待因超时或取消而结束时，把仍为 `pending` 的审批记录条件更新为 `canceled`。
- 审批决定只能由审批人通过 `POST /approvals/{id}/decision` 提交（见 `docs/api/README.md` 4.9）；审批状态通过 REST `GET /approvals` 查询，不新增 SSE 事件。
- 可重试配置：不支持（`retry` 字段报 `INVALID_CONFIG`）；节点不产生额外业务日志。

### 4.10 code — 受限 JavaScript 代码节点（第二版）

```json
{
  "id": "code_1",
  "type": "code",
  "name": "格式化结果",
  "config": {
    "input": "{{ json_1.value }}",
    "code": "return { message: input.orderId, total: input.items.length };"
  }
}
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| input | 是 | 模板字符串，≤ 2000 字符；按模板求值规则求值（整串为单个引用时保留原始类型，否则为字符串），结果作为脚本全局变量 `input` 传入（非 JSON 值先按模板规则转换） |
| code | 是 | JavaScript 函数体源码（ES5.1），≤ 4000 字符，**非模板**；脚本内可使用全局 `input`，通过顶层 `return` 返回结果 |

- 运行时：受限 JavaScript 沙箱（ADR-0009，纯 Go 解释器 goja，不注入任何宿主机能力）。
  - 可用：ES5.1 语言内建、`JSON`、`Math`、`String`/`Number`/`Boolean`/`Array`/`Object`/`RegExp`/`Date` 等纯计算能力；不提供 `require`/`import`/`fetch`/`XMLHttpRequest`/`process`/文件/环境变量/定时器/`eval`/`Function` 等宿主机或动态代码能力（`eval`/`new Function` 禁用或不可用）。
  - 脚本以函数体方式执行，`input` 为只读深拷贝的 JSON 值；顶层 `return` 返回值必须是 JSON 可序列化值（object/array/string/number/boolean/null；`undefined` 视为 `null`；函数、Symbol、BigInt、循环引用等 → `CODE_EXECUTION_FAILED`）。
  - 执行受节点 `timeoutMs` 与 `context.Context` 限制：超时/取消时中断脚本，按通用语义得到 `NODE_TIMEOUT` / `canceled`；单线程顺序执行，不允许并发/异步。
  - 沙箱仅用于个人工作流中的纯数据变换，不承诺抵御恶意资源耗尽（ADR-0009 记录残余风险）；脚本长度 ≤ 4000、禁止 retry。
- 边的 handle：入边 `in`，出边 `out`。
- 节点运行 `input`（求值后）：`{input: <求值结果>, code: "<脚本源码>"}`。
- 节点输出：`{"value": <脚本返回值>}`；下游可用 `{{ code_1.value }}` / `{{ code_1.value.field }}`。
- 错误码：`CODE_EXECUTION_FAILED`（语法错误、运行期异常、返回值不可 JSON 序列化；不可重试）；`NODE_TIMEOUT`（超时）；`TEMPLATE_*`（input 模板）；`APPROVAL` 等不适用。
- 可重试配置：不支持（`retry` 字段报 `INVALID_CONFIG`）；节点不产生额外业务日志。

## 5. 边（Edge）

```json
{ "id": "e_1", "source": "start_1", "sourceHandle": "out", "target": "llm_1", "targetHandle": "in" }
```

| 字段 | 说明 |
| --- | --- |
| id | 唯一，`^[a-zA-Z0-9_-]{1,64}$` |
| source / target | 必须指向存在的节点 |
| sourceHandle | 出边槽位：非条件节点固定 `"out"`；`condition` 节点为 `"true"` 或 `"false"` |
| targetHandle | 入边槽位：固定 `"in"` |

约束：

- 不允许自环；不允许 `(source, sourceHandle, target)` 重复的边（同一对节点从不同条件分支连到同一目标是允许的，因为 `sourceHandle` 不同）。
- `start` 不能有入边；`end` 不能有出边。
- 除 `start` 外每个节点至少一条入边；除 `end` 外每个节点至少一条出边。
- 条件节点的 `true`、`false` 两个 handle 必须各有一条出边（且只能各有一条）。
- 连线方向由用户决定，引擎不要求 `source` 在拓扑上先于 `target` 的绘制顺序。

## 6. 模板与条件表达式

### 6.1 模板语法

- 语法：`{{ 路径 }}`，花括号内侧允许空白。路径格式：`根( .key | [非负整数] )*`。
  - `根`：某个**祖先节点**的 ID，或保留根 `run`。
  - 示例：`{{ start.question }}`、`{{ llm_1.text }}`、`{{ http_1.body.data.items[0].name }}`、`{{ kb_1.context }}`、`{{ run.id }}`。
- 保留根 `run` 的可用字段：`run.id`（运行 ID）、`run.mode`（`debug`/`published`）、`run.triggerSource`。
- 一个字符串可以包含多个模板片段和普通文本：`"问题：{{ start.question }}，资料：{{ kb_1.context }}"`。
- **求值规则**：
  - 整个字符串恰好是一个 `{{ 路径 }}`（前后可有空白）时，返回引用的**原始类型值**（对象、数组、数字、布尔、null 均可）。
  - 否则按字符串插值：文本原样保留；引用值为 string 直接拼接，number/boolean 用十进制/`true`/`false`，null 拼为空串，object/array 序列化为紧凑 JSON 后拼接。
- **错误规则**：路径不存在、对 null 取字段、数组下标越界均导致节点失败，错误码 `TEMPLATE_RESOLVE_ERROR`，错误信息包含节点 ID、原模板和失败路径。
- 字符串中任何不匹配 `{{ 路径 }}` 语法的 `{{` 都视为语法错误（`TEMPLATE_SYNTAX`）；需要输出字面量 `{{` 时第一版不支持转义（提示词中请避免连续双花括号）。单个 `{` `}`（例如 JSON 示例）不受影响。
- **作用域与依赖规则**：只能引用**祖先节点**（沿边反向可达）或 `run`；校验器对有向图做可达性判断，引用非祖先节点报 `NON_ANCESTOR_REF`。由此保证"节点被执行时，它引用的所有节点都一定已经成功执行"（因为被跳过的节点会跳过其所有后代，见第 7 节）。`end` 节点的引用还有支配（dominance）要求，见 7.2。

允许使用模板的字段：`end.outputs[].value`、`llm.systemPrompt`、`llm.userPrompt`、`condition` 表达式中的 `left`/`right`、`http.url`、`http.headers[].value`、`http.query[].value`、`http.body` 的字符串叶子、`knowledge.query`、`agent.systemPrompt`、`agent.userPrompt`，`agent.tools[type=http]` 的 `url` / `headers[].value` / `query[].value` / `body` 字符串叶子，`json_parse.input`，`human_approval.title` / `human_approval.description`，以及 `code.input`。

### 6.2 条件表达式

表达式是递归结构，最大嵌套深度 3，叶子总数 ≤ 20：

```json
// 组合（根必须是 group）
{ "type": "group", "logic": "and", "conditions": [ /* Condition | Group */ ] }

// 叶子
{ "type": "condition", "left": "<模板>", "operator": "contains", "right": "<模板或字面量>" }
```

- `logic`：`and`（全部为真）/ `or`（任一为真）。`conditions` 1～20 项。
- `left`、`right` 都是模板字符串：`"{{ llm_1.text }}"` 引用变量；`"退款"` 这样的不含 `{{` 的字符串就是字面量 `"退款"`；`"123"` 是字符串 `"123"`，在数值比较时按数值处理。
- 运算符：

| 运算符 | 需要 right | 语义 |
| --- | --- | --- |
| `eq` / `neq` | 是 | 相等比较（规则见下） |
| `gt` / `gte` / `lt` / `lte` | 是 | 数值比较：两边都能转为数字（number 或可解析为十进制数的 string）时按数值比较；否则结果为 `false`（`neq`/`eq` 除外） |
| `contains` / `not_contains` | 是 | left 为 string：right 转字符串后做子串判断（大小写敏感）；left 为 array：判断元素相等（同 eq 规则）；其他类型：`false` |
| `starts_with` / `ends_with` | 是 | left、right 均为 string 时做前缀/后缀判断，否则 `false` |
| `in` / `not_in` | 是 | right 必须为 array（否则 `false`）；判断 left 是否在数组中（元素相等同 eq 规则） |
| `is_empty` / `is_not_empty` | 否 | `null`、`""`、空数组、空对象视为空；`0`、`false` 不视为空 |

- `eq` 规则：两边同为 number 或同为 boolean → 值相等；同为 string → 字节相等；同为 object/array → 深比较；一边是 number、另一边是可解析为数字的 string → 数值比较；其余跨类型情况 → `false`。
- 求值顺序：先求值 `left` 和 `right`（按模板规则）；任一模板求值失败 → 节点失败 `TEMPLATE_RESOLVE_ERROR`。
- 第一版**不支持**：算术、函数调用、正则、对字符串做 JSON 解析。若需要按 LLM 返回的 JSON 字段分支，第二版可通过新增 `json_parse` 变换节点或条件运算符 `json_path` 实现（已列为后续扩展）。

## 7. 执行语义

### 7.1 边的状态

运行开始时所有边为 `unresolved`。某节点成功结束后，其出边被解析：

- 非条件节点：全部出边 → `fired`。
- `condition` 节点：`sourceHandle == "true"` 或 `"false"` 与 `result` 一致的那条 → `fired`，另一条 → `skipped`。

### 7.2 节点状态转换与调度规则

节点运行状态：`pending` → `running` → `succeeded` | `failed` | `canceled`；或 `pending` → `skipped`。

调度规则（对每个节点 v）：

1. **可执行**：
   - 普通节点（`start` / `llm` / `condition` / `http` / `knowledge` / `agent` / `json_parse` / `human_approval` / `code`）：v 的所有入边都已解析，且**全部为 `fired`**（严格 AND 汇合）；`start` 无入边，恒满足。
   - `end` 节点：v 的所有入边都已解析，且**至少一条为 `fired`**（OR 汇合）。允许 1～10 个 `end`，使条件分支可以各自结束自己的子图。
2. **跳过**：v 的所有入边都已解析，但不满足上述可执行条件（至少一条入边为 `skipped`）→ 标记 `skipped`（`input` / `output` 为 null），其所有出边立即标为 `skipped`，并递归应用到后继节点。
3. 否则 v 继续等待（尚有入边未解析）。

推论与边界：

- 被跳过的节点会跳过其后代，因此普通节点**只要执行，它的全部祖先都已成功执行**——这是普通节点模板"引用必然能解析"的保证。
- 普通节点是严格 AND 汇合：把条件分支的两路汇到一个普通节点，会因一路 `skipped` 导致该节点被跳过。所以条件分支应各自流向一个 `end`，第一版不支持"部分执行"的普通节点合并结果（有意识的取舍，合并语义列为第二版扩展）。
- 因为 `end` 是 OR 汇合，`end.outputs` 不能引用"可能被跳过"的节点。校验规则：对 `end` 节点，被引用节点必须**支配**（dominate）该 `end`——从 `start` 到该 `end` 的每条路径都经过被引用节点。这等价于"只要该 `end` 执行，被引用节点一定已成功"：`end` 执行意味着存在一条从 `start` 到该 `end` 的全 `fired` 路径，该路径必然经过被引用节点，而全 `fired` 路径上的节点都已成功执行。违反时报 `NON_ANCESTOR_REF`。
- 典型合法写法：条件分支各自的 `end` 可以引用**本分支内**的节点（它们支配该 `end`），例如 `end_true` 引用 `http_1`；分支前的节点也支配各分支的 `end`。不能引用其他分支的节点；若两个分支汇入同一个 `end`，则只能引用分支前的节点（任一分支内的节点都不支配该 `end`）。
- 支配关系计算（校验时所有节点均从 `start` 可达）：`dom(start) = {start}`；其他节点 n：`dom(n) = {n} ∪ ⋂ dom(p)`（p 取 n 的全部前驱）。
- 校验器要求每个条件节点的 `true`、`false` 句柄各有且仅有一条出边，且从每个节点出发都能到达某个 `end`（`CANNOT_REACH_END`）。因此无论条件取何值，至少有一个 `end` 会被执行（运行时的 `NO_EXECUTABLE_END` 仅作为防御性兜底）。
- 运行输出：一次运行可能有多个 `end` 执行（并行分支各自到达 `end`）。运行 `output` 取**第一个成功的 `end`**——按 `end.id` 字典序最小者。顺序分支（条件二选一）下只有命中的 `end` 执行；并行分支下每个 `end` 都会执行并记录各自的 `output`，只有字典序最小者进入运行 `output`。

### 7.3 节点运行记录字段语义（按类型）

| 类型 | node_runs.input（求值后） | node_runs.output |
| --- | --- | --- |
| start | 与 `workflow_runs.input` 相同（已按 `start.inputs` 校验并补默认；原始未补默认的请求体不单独持久化） | 校验并补默认后的输入对象（与 input 相同） |
| end | outputs 求值结果对象 | 与 input 相同 |
| llm | `{modelConfigId, systemPrompt, userPrompt, temperature, maxTokens}` | `{text}` |
| condition | `{expression: 左右值已求值的表达式树}` | `{result}` |
| http | `{method, url, headers, query, body}` | `{statusCode, headers, body, truncated}` |
| knowledge | `{knowledgeBaseId, query, topK, scoreThreshold}` | `{chunks, context}` |
| agent | `{modelConfigId, systemPrompt, userPrompt, temperature, maxTokens, maxIterations, tools}`（tools 为求值后的工具配置） | `{text, iterations, toolCallCount}` |
| json_parse | `{input, path}`（input 为模板求值后的字符串） | `{value}` |
| human_approval | `{title, description}` | `{approved: true, comment}`（拒绝时节点失败，无 output） |
| code | `{input, code}` | `{value}` |

- `input` / `output` 序列化后超过 64KB 时截断为 `{"truncated": true, "preview": "<前 4KB 文本>"}`；output 截断时 `output_truncated=1`。

### 7.4 时间、重试、取消、失败

- 每个节点：`context.WithTimeout(节点超时)`。超时 → `NODE_TIMEOUT`（可重试）。
- 重试：仅当 `err.Retryable == true` 且 `attempt < maxAttempts`；每次尝试都重新求值模板（引用的上游输出不变）。`attempt` 递增，`started_at` 为首次开始时间，`duration_ms` 为最后一次尝试耗时，`error_code/error_message` 为最后一次失败信息。
- 运行整体超时 → 运行 `timed_out`，`errorCode=RUN_TIMEOUT`；在途节点 context 取消，记 `canceled`。
- 用户取消 → 运行 `canceled`，`errorCode=RUN_CANCELED`；在途节点 `canceled`；未开始节点保持 `pending`。
- 节点最终失败（不可重试或重试耗尽） → 运行 `failed`，`errorCode` = 该节点错误码，`errorMessage` = `节点「{name}」执行失败：{message}`；在途节点 `canceled`；未开始节点保持 `pending`；已 `skipped` 的保持 `skipped`。
- 被 `canceled` 的在途节点不计为 `failed`，不覆盖 run 的根因错误。
- 运行成功条件：至少一个 `end` 执行成功，且所有可到达的节点要么成功要么被跳过。调度器判定"没有在途节点且就绪队列为空"时，若已有 `end` 成功 → `succeeded`；否则 → `failed` + `NO_EXECUTABLE_END`。
- 运行输出 `output` = 第一个成功的 `end` 的输出对象（按 `end.id` 字典序）。

### 7.5 运行时错误码（node_runs.error_code / workflow_runs.error_code）

| 错误码 | 可重试 | 适用节点 | 说明 |
| --- | --- | --- | --- |
| `TEMPLATE_SYNTAX` | 否 | 所有含模板的 | 模板语法错误（校验期通常已拦截） |
| `TEMPLATE_RESOLVE_ERROR` | 否 | 所有含模板的 | 引用路径不存在/类型不可取字段/越界 |
| `NODE_TIMEOUT` | 是 | 全部 | 节点执行超时 |
| `NODE_EXECUTION_FAILED` | 否 | 全部 | 未归类的节点错误 |
| `MODEL_CONFIG_NOT_FOUND` | 否 | llm / agent | 模型配置不存在/不属于当前用户/kind 不符 |
| `LLM_CALL_FAILED` | 是* | llm / agent | 上游模型调用失败（*网络、超时、429、5xx 可重试；400/401/403 不可重试） |
| `AGENT_MAX_ITERATIONS` | 否 | agent | 达到 `maxIterations` 轮后模型仍请求调用工具 |
| `JSON_PARSE_FAILED` | 否 | json_parse | input 求值结果不是字符串，或字符串不是合法 JSON |
| `JSON_PATH_NOT_FOUND` | 否 | json_parse | path 指向的键/下标不存在或当前值类型不匹配 |
| `APPROVAL_REJECTED` | 否 | human_approval | 审批被拒绝 |
| `CODE_EXECUTION_FAILED` | 否 | code | 脚本语法错误、运行期异常或返回值不可 JSON 序列化 |
| `HTTP_REQUEST_FAILED` | 是* | http | 请求失败或 `failOnHttpError` 下状态码 ≥400（*网络、超时、429、5xx 可重试） |
| `SSRF_BLOCKED` | 否 | http | 目标地址被安全策略拒绝 |
| `KNOWLEDGE_BASE_NOT_FOUND` | 否 | knowledge | 知识库/向量模型配置不存在 |
| `KNOWLEDGE_RETRIEVE_FAILED` | 是 | knowledge | Embedding 或 Qdrant 调用失败 |
| `RUN_TIMEOUT` | — | run | 运行整体超时 |
| `RUN_CANCELED` | — | run | 用户取消 |
| `NO_EXECUTABLE_END` | — | run | 没有任何 `end` 节点成功执行 |
| `INTERNAL_ERROR` | — | run/node | 引擎内部错误（panic 恢复等） |

### 7.6 运行结果任务清单约定（第二版 V2-R8）

`run.output`（第一个成功 `end` 节点的输出对象）可选包含顶层 `tasks` 数组，用于把结果渲染为可勾选的每日/分组任务清单：

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| tasks | 否 | 数组，0～200 项 |
| tasks[].id | 是 | 字符串，1～64 字符，符合 `^[A-Za-z0-9_.:-]+$`，同一次运行内唯一；作为清单项标识与勾选状态持久化键 |
| tasks[].title | 是 | 字符串，1～200 字符，任务标题 |
| tasks[].date | 否 | 字符串，0～64 字符，分组标签（如 `Day 1`、`第 1 天`、`2026-12-30`）；缺省归入未分组；前端按首次出现顺序渲染分组 |
| tasks[].detail | 否 | 字符串，0～1000 字符，任务说明（可选） |

- `tasks` 位于运行输出顶层，与 `answer` / `markdown` 等其他输出字段并存：前端继续展示主结果（Markdown 等），并在下方渲染任务清单。
- 勾选状态**不写入** `run.output`，而是通过 `docs/api/README.md` 4.10 的清单接口按 `(run_id, task_id)` 持久化（`docs/database.md` 2.13）；同一运行的所有可见者读取同一份勾选状态，仅运行触发者可修改。
- `tasks` 缺失或非法（非数组、缺必填字段、id 重复/非法、超长等）时：前端忽略清单渲染，仅按普通结果展示；后端勾选接口校验 `taskId` 必须存在于该运行输出中合法的 `tasks`，否则返回 `40001`。

## 8. 校验规则与错误码

校验器输入：定义 JSON + `ValidateContext`（查库得到：当前用户的 chat 模型配置 ID 集合、知识库 ID 集合与归属）。校验是纯函数，不写库；供 `POST /workflows/:id/validate`、保存草稿（返回警告）、发布（阻断）共用。

校验错误结构（API 返回）：

```json
{ "code": "GRAPH_CYCLE", "nodeId": "llm_1", "edgeId": null, "path": "nodes[2]", "message": "工作流中存在环：llm_1 → cond_1 → llm_1" }
```

`severity` 分 `error`（阻断发布）与 `warning`（不阻断）：第一版除"未使用的模型配置"外基本都为 error。

| 错误码 | 触发条件 |
| --- | --- |
| `SCHEMA_INVALID` | JSON 结构/类型不符、schemaVersion 非 1、未知顶层字段 |
| `SIZE_EXCEEDED` | 定义 > 512KB，或节点 > 100，或边 > 200 |
| `INVALID_NODE_ID` | 节点 ID 不匹配规则或是保留字 `run`/`sys` |
| `DUPLICATE_NODE_ID` | 节点 ID 重复 |
| `UNKNOWN_NODE_TYPE` | 不支持的节点类型（未在该版本定义的任意 type） |
| `INVALID_CONFIG` | 节点 config 字段缺失、类型/范围错误、出现未知字段、`retry` 用于不支持的类型等 |
| `INVALID_HANDLE` | 边 handle 与节点类型不匹配；条件节点 true/false 出边不是各恰好一条 |
| `EDGE_ENDPOINT_NOT_FOUND` | 边引用了不存在的节点 |
| `DUPLICATE_EDGE` | `(source, sourceHandle, target)` 重复 |
| `SELF_LOOP` | 自环边 |
| `INVALID_EDGE_ID` / `DUPLICATE_EDGE_ID` | 边 ID 不合法/重复 |
| `MISSING_START` / `MULTIPLE_START` | start 节点数量不是 1 |
| `MISSING_END` / `TOO_MANY_END` | end 节点数量不在 1～10 |
| `INVALID_START_EDGE` / `INVALID_END_EDGE` | start 有入边 / end 有出边 |
| `MISSING_INCOMING` / `MISSING_OUTGOING` | 非 start 节点无入边 / 非 end 节点无出边 |
| `GRAPH_CYCLE` | 存在有向环 |
| `UNREACHABLE_NODE` | 从 start 不可达 |
| `CANNOT_REACH_END` | 从该节点出发无法到达任何 end |
| `TEMPLATE_SYNTAX` | 模板语法错误（路径中 `path` 指向具体字段） |
| `NON_ANCESTOR_REF` | 引用节点不是祖先；或 `end` 节点引用了不支配该 `end` 的节点（存在一条从 `start` 到该 `end` 的路径不经过它，运行时可能被跳过） |
| `INVALID_VARIABLE_REF` | 引用路径的根不是节点 ID 或 `run`；或引用了 `run` 不存在的字段 |
| `MODEL_CONFIG_NOT_FOUND` | llm / agent 的 `config.modelConfigId` 不存在 / 不属于当前用户 / kind ≠ chat |
| `KNOWLEDGE_BASE_NOT_FOUND` | knowledge.config.knowledgeBaseId，或 agent.tools[type=knowledge].knowledgeBaseId 不存在 / 不属于当前用户 |
| `INVALID_CONDITION` | 表达式结构非法（根不是 group、嵌套过深、叶子 > 20、运算符不支持、缺 right） |

校验执行顺序：结构 → 大小 → 节点（ID、类型、config）→ 边 → 图（start/end 数量、连通性、环、handle 计数）→ 模板与引用（祖先 / end 支配）→ 资源引用（模型、知识库）。所有错误一次性返回（最多 100 条）。

说明：`start.inputs` / `end.outputs` 的 `name` 与节点 ID 分属不同命名空间，互不冲突。`run`、`sys` 仅作为模板保留根，不参与 `inputs[].name` 限制（但为避免混淆，`inputs[].name` 也不能是 `run`；`sys` 允许）。`json_parse.path` 不符合 4.8 的静态路径格式时报 `INVALID_CONFIG`。

## 9. 完整示例

工作流：知识库问答（对应 requirements.md场景 A）

```json
{
  "schemaVersion": 1,
  "nodes": [
    {
      "id": "start_1", "type": "start", "name": "开始", "position": { "x": 0, "y": 120 },
      "config": { "inputs": [ { "name": "question", "type": "string", "required": true, "description": "请输入你的问题" } ] }
    },
    {
      "id": "kb_1", "type": "knowledge", "name": "检索售后政策", "position": { "x": 240, "y": 120 },
      "config": { "knowledgeBaseId": 1, "query": "{{ start.question }}", "topK": 4, "scoreThreshold": 0 }
    },
    {
      "id": "llm_1", "type": "llm", "name": "生成回答", "position": { "x": 480, "y": 120 },
      "timeoutMs": 60000,
      "retry": { "maxAttempts": 2, "backoffMs": 1000 },
      "config": {
        "modelConfigId": 1,
        "systemPrompt": "你是售后客服。只根据给定资料回答，资料中没有的内容请回答“暂无相关信息”。",
        "userPrompt": "资料：\n{{ kb_1.context }}\n\n问题：{{ start.question }}",
        "temperature": 0.3,
        "maxTokens": 1024
      }
    },
    {
      "id": "end_1", "type": "end", "name": "结束", "position": { "x": 720, "y": 120 },
      "config": { "outputs": [ { "name": "answer", "value": "{{ llm_1.text }}" } ] }
    }
  ],
  "edges": [
    { "id": "e1", "source": "start_1", "sourceHandle": "out", "target": "kb_1", "targetHandle": "in" },
    { "id": "e2", "source": "kb_1", "sourceHandle": "out", "target": "llm_1", "targetHandle": "in" },
    { "id": "e3", "source": "llm_1", "sourceHandle": "out", "target": "end_1", "targetHandle": "in" }
  ]
}
```

条件分支示例（对应场景 B 的骨架）：

```
start_1 → llm_1(意图判断) → cond_1
cond_1 --true--> http_1 → end_true
cond_1 --false--> llm_2 → end_false
```

- `end_true.config.outputs = [{"name":"answer","value":"{{ http_1.body.message }}"}]`（`http_1` 支配 `end_true`：从 start 到 end_true 的路径必经 http_1）。
- `end_false.config.outputs = [{"name":"answer","value":"{{ llm_2.text }}"}]`。
- 运行输出取最先成功的 end（顺序分支下即命中的那个），对象为 `{"answer": "..."}`。

用户发起 `POST /workflows/2/runs {"mode":"published","input":{"question":"订单 123 什么时候发货"}}`。若 `cond_1` 为 true：`http_1`、`end_true` 为 `succeeded`，`llm_2`、`end_false` 为 `skipped`，`end_true` 被记录为运行输出。

## 10. 限制汇总

| 项 | 限制 |
| --- | --- |
| 定义大小 | ≤ 512KB |
| 节点数 | 1～100 |
| 边数 | 0～200 |
| 节点 ID | `^[a-zA-Z][a-zA-Z0-9_]{0,31}$`，不含 `run`/`sys` |
| 节点名称 | ≤ 50 字符 |
| start 输入数 / end 输出数 | 1～20 / 1～20 |
| 条件表达式 | 嵌套 ≤ 3，叶子 ≤ 20 |
| 模板字符串长度 | 提示词 ≤ 8000 字符；其他 ≤ 2000 字符 |
| 节点输出/输入落库 | 超过 64KB 截断 |
| 单次运行日志 | ≤ 2000 条 |
| 运行输出 | ≤ 64KB（超出按截断规则） |

## 11. Schema 演进

- `schemaVersion` 用于未来不兼容变更；第一版只接受 `1`。
- 新增可选字段（向后兼容）不升版本；新增节点类型在校验器与前端能力表中体现，不需要升版本。
- 第二版已启用 `agent`（4.7 与 ADR-0007）、`json_parse`（4.8）、`human_approval`（4.9 与 ADR-0008）与 `code`（4.10 与 ADR-0009）；未定义节点类型仍以 `UNKNOWN_NODE_TYPE` 拒绝。
