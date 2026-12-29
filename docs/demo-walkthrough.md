# 演示手册（场景 A / B / C）

对应 `docs/requirements.md` 第 7 节的三条验收故事。演示前提：后端、Web、四个中间件均已运行（见根 `README.md` 快速开始），且已准备可用的 DeepSeek（或 OpenAI 兼容）对话模型与 OpenAI 兼容 Embedding 服务。

## 准备

1. 在 Web 注册账号并登录（演示建议用 `demo` / `demo1234`）。
2. 「模型配置」创建两条配置并都点「测试」通过：
   - `chat`：provider 选 DeepSeek 或 OpenAI 兼容，填 baseUrl / model / apiKey；
   - `embedding`：provider 选 OpenAI 兼容，填 baseUrl / model / dimensions（如 `BAAI/bge-m3` 1024）。
3. 「知识库」创建知识库（如“售后政策”，选择 embedding 配置），上传 `docs/examples/refund-policy.md`，等待状态变为 `ready`，用问题“退款多久到账”做检索测试，应能召回“退款到账时间”片段。

## 场景 A：知识库问答（Web 编排 + 调试 + 发布）

1. 「工作流」新建工作流（如“售后问答”），进入编辑器。
2. 用 `docs/examples/workflow-a-kb-qa.json` 的定义替换当前画布（编辑器支持导入定义；或通过 API `PUT /api/v1/workflows/{id}/draft` 写入），把 `knowledgeBaseId`、`modelConfigId` 改成准备步骤里的真实 ID。
3. 点「校验」应显示通过；点「调试」，输入“退款多久到账”，观察节点依次 `pending → running → succeeded`，最终输出包含退款到账时间的回答。
4. 点「发布」生成 v1，工作流状态变为“已发布”。
5. 到「已发布」页可看到该工作流，可由其他已登录用户填写参数运行。

## 场景 B：条件分支 + 外部请求（已发布工作流由 Web 运行端触发）

1. 新建工作流（如“订单助手”），导入 `docs/examples/workflow-b-condition-http.json`，替换 `modelConfigId` 为真实 ID（`http_1` 默认指向 `https://httpbin.org/anything`，可改为自己的公网接口；注意 HTTP 节点禁止访问回环/私网地址）。若使用推理型模型（如 OpenCode Go 的 `deepseek-v4.1-flash`），`llm_1` 的 `maxTokens: 16` 可能全部被推理过程消耗而导致输出为空，请将其调大（如 256～512）。
2. 校验通过后发布。
3. 在「已发布」页打开该工作流：
   - 输入“帮我查一下订单 12345 的物流” → 意图判断含“订单” → `true` 分支执行 `http_1`、`end_true`，`llm_2`、`end_false` 显示 `skipped`，输出包含请求 URL；
   - 输入“你们几点上班” → `false` 分支执行 `llm_2`、`end_false`，`http_1`、`end_true` 显示 `skipped`。
4. 到「运行记录」查看该次运行的节点详情与日志；作者账号登录后也能在自己的运行记录里看到他人触发的运行。

## 场景 C：失败与观测

1. 复制任意工作流为“失败演示”，把 `http` 节点 URL 改为不可达地址（如 `https://nonexistent.invalid/`）或把 `llm` 节点引用的模型配置改成密钥错误/已删除的配置。
2. 调试运行后：
   - 节点记录显示失败节点的 `errorCode`、`errorMessage`、尝试次数（可重试错误按配置重试）；
   - 已成功的上游节点保留输出；运行 `failed`，`errorCode` 为对应节点错误码；
   - 在运行详情查看日志与各节点耗时。
3. 运行中点击「取消」→ 运行进入 `canceled`，在途节点为 `canceled`，未开始节点保持 `pending`。

## 命令行核对（可选）

```bash
# 登录拿 token
curl -s -X POST http://localhost:8080/api/v1/auth/login -H 'Content-Type: application/json' \
  -d '{"username":"demo","password":"demo1234"}'
# 带 token 访问
curl -s http://localhost:8080/api/v1/workflows -H "Authorization: Bearer <accessToken>"
# 健康检查
curl -s http://localhost:8080/readyz
```
