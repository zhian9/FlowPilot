# 示例工作流

这两个 JSON 可用于演示 / 验收（对应 `docs/requirements.md` 第 7 节场景 A、B），也可通过编辑器导入或直接 `PUT /api/v1/workflows/{id}/draft` 写入草稿（先创建工作流）。

| 文件 | 场景 | 用到的节点 |
| --- | --- | --- |
| `workflow-a-kb-qa.json` | A：知识库问答 | start → knowledge → llm → end |
| `workflow-b-condition-http.json` | B：条件分支 + 外部 HTTP | start → llm → condition →（true）http → end_true /（false）llm_2 → end_false |

## 使用前需要替换的 ID

定义中的资源 ID 为示例占位值，导入/粘贴前请改成你自己账号下的真实 ID：

| 占位 | 含义 | 如何获取 |
| --- | --- | --- |
| `modelConfigId: 1` | 你的 `chat` 类型模型配置 ID | `GET /api/v1/model-configs?kind=chat` |
| `knowledgeBaseId: 1` | 你的知识库 ID（仅场景 A） | `GET /api/v1/knowledge-bases` |

## 场景 B 的 HTTP 地址

`workflow-b-condition-http.json` 中 `http_1` 使用 `https://httpbin.org/anything?q=...` 作为公开演示接口（返回 JSON，`body.url` 回显请求地址）；演示时也可改为你自己的可达接口（HTTP 节点受 SSRF 防护约束：禁止回环/私网/链路本地地址）。

## 提示

- 场景 B 中 `end_true` 引用 `http_1.body.url`、`end_false` 引用 `llm_2.text`：它们都**支配**各自的 `end`，符合 `docs/workflow-engine.md` 7.2 的 end 引用规则。
- 发布前先点「校验」，确认 `valid=true`；`llm` 节点需要已配置并测试通过的对话模型，场景 A 还需要一个 `embedding` 类型模型配置来创建知识库并上传文档。
