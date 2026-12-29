# ADR-0005：双端认证（JWT + 微信小程序登录）

- 状态：已采纳（第一阶段设计）
- 日期：2026-12-29

## 背景

Web 端与微信小程序共用同一后端 API 和用户体系。Web 使用账号密码，小程序使用微信登录；需要统一令牌机制并支持登出/吊销。

## 决策

1. **Access Token**：JWT HS256，`sub=userId`，有效期 30 分钟，无状态校验；过期返回 `40102`，前端用 Refresh Token 刷新后重放一次。
2. **Refresh Token**：32 字节随机串（base64url），服务端只存 `sha256` 后的 Redis 键（TTL 14 天），刷新时轮换（旧键删除、签发新对），登出删除当前键；失败统一 `40101`。
3. **微信登录**：`POST /auth/wechat/login {code}` → 后端用环境变量中的 `WECHAT_APPID/WECHAT_SECRET` 调 `jscode2session` → `openid` → `user_identities(provider='wechat_mini', open_id)` 查找；不存在则创建无密码用户并绑定 → 签发与 Web 相同的 TokenPair。未配置微信凭据时返回 `50301`，小程序保留账号密码登录作为降级路径。
4. 第一版不做微信账号与已有账号的绑定/合并；`users.role` 预留，不实现 RBAC。
5. Token 不落 cookie，由前端存储并在 `Authorization` 头携带；SSE 通过 `fetch` 流式请求携带同一头。

## 理由

- 短效 JWT + 可吊销 Refresh Token 兼顾无状态校验性能与登出能力，实现量小（一个 Redis 键结构）。
- 双端共用 TokenPair，API 无需区分客户端类型（仅用 `X-Client` 记录触发来源）。
- `user_identities` 表为将来接入其他第三方身份预留。

## 后果

- Access Token 在过期前无法单独吊销（可接受：30 分钟内自然过期；账号禁用通过数据库状态在鉴权中间件/关键接口检查）。
- Refresh Token 依赖 Redis 持久化；Redis 清空会导致所有用户需要重新登录（可接受）。
- 小程序真机演示依赖 AppID 与域名配置，已记录为风险 R4 与降级方案。
