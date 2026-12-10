# SimpleMaaS

自托管的 MaaS（Model as a Service）平台：对外提供 **OpenAI 兼容的统一 API**，对内聚合主流第三方大模型，内置计费、配额、限流与用量统计。

## 特性

- **统一接口**：`/v1/chat/completions`、`/v1/embeddings`、`/v1/models`，支持 SSE 流式输出与 Function Calling 透传
- **多模型聚合**：OpenAI、Azure OpenAI、Anthropic Claude、Google Gemini、通义千问、DeepSeek、Kimi、豆包、文心一言、智谱 GLM、Groq、Mistral 及任意 OpenAI 兼容服务
- **格式转换**：Claude Messages ↔ OpenAI 请求/响应/流式双向转换；Gemini、文心、通义等优先走官方 OpenAI 兼容端点
- **路由与容错**：按模型加权轮询选择渠道，失败自动切换（最多 3 次重试）
- **计费配额**：按 Token 精确计费（输入/输出分别计价），Key 总额度、日限额、用户配额三道闸；上游未返回 usage 时自动估算兜底
- **限流**：按 Key 配置 QPM / TPM，基于 Redis 原子计数，Redis 不可用时自动降级
- **统计看板**：今日汇总、用量趋势、模型/渠道分布、调用日志多维检索；每日聚合任务写入 `usage_stats_daily`
- **一键部署**：Docker Compose（PostgreSQL + Redis + 后端 + Nginx 前端）

## 技术栈

| 层 | 技术 |
|---|---|
| 后端 | Go 1.22 · Gin · GORM · PostgreSQL 16 · Redis 7 |
| 前端 | Vue 3 · TypeScript · Vite · Element Plus · ECharts |
| 部署 | Docker Compose · Nginx |

## 快速开始

```bash
git clone https://github.com/haoliying/SimpleMaaS.git
cd SimpleMaaS/deploy
cp .env.example .env
vim .env                 # 修改 POSTGRES_PASSWORD、REDIS_PASSWORD、JWT_SECRET
./deploy.sh install
```

启动后访问 `http://<服务器IP>`，默认管理员 `admin / maas123456`（请立即修改）。

### 复用已有的 PostgreSQL / Redis（可选）

如果服务器上已有这两个组件，可以只启动后端 + 前端两个容器：

1. 在已有 PostgreSQL 中准备数据库：
   ```sql
   CREATE USER maas WITH PASSWORD '你的密码';
   CREATE DATABASE maas_platform OWNER maas;
   ```
2. 编辑 `deploy/.env`：
   ```bash
   USE_EXTERNAL_DB=true
   EXTERNAL_PG_HOST=host.docker.internal   # 同机部署用这个；远程实例填实际地址
   EXTERNAL_PG_PASSWORD=你的密码
   EXTERNAL_REDIS_HOST=host.docker.internal
   EXTERNAL_REDIS_PASSWORD=                # 无密码留空
   ```
3. 同样执行 `./deploy.sh install`（脚本自动切换到 `docker-compose.external.yml`，不再启动数据库容器）

### 复用已有的 Nginx（仅后端模式，可选）

如果 Nginx 也已存在（Docker 容器），可以只启动 `maas-backend` 一个容器：

1. `.env` 中同时设置 `USE_EXTERNAL_DB=true` 和 `USE_EXTERNAL_NGINX=true`
2. `./deploy.sh install`（使用 `docker-compose.backend-only.yml`）
3. 构建前端静态文件：`cd frontend && npm install && npm run build`，把 `dist` 交给你的 Nginx 托管
4. Nginx 配置参考 `deploy/nginx-external.conf.example`，并把 Nginx 容器接入同一网络：
   ```bash
   docker network connect maas-network <你的nginx容器名>
   ```

## 使用 API

1. 管理后台 → 渠道管理 → 新建渠道（填上游 API Key、Base URL）并为渠道添加模型和价格
2. 密钥管理 → 创建 API Key（保存一次性的 `maas-xxxx` 密钥）
3. 像调用 OpenAI 一样调用：

```bash
curl http://localhost/v1/chat/completions \
  -H "Authorization: Bearer maas-xxxxxxxx" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "deepseek-chat",
    "messages": [{"role": "user", "content": "你好"}],
    "stream": true
  }'
```

## 目录结构

```
backend/   Go 服务（cmd/server 入口，internal 分层：config/model/repository/service/handler/middleware）
frontend/  Vue 3 管理后台
deploy/    Dockerfile、docker-compose.yml、nginx.conf、deploy.sh
```

## 开发

```bash
cd backend && go run ./cmd/server -config ./internal/config/config.yaml
cd frontend && npm install && npm run dev
```

## 许可

MIT
