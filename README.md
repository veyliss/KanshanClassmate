# 看山同学

一个能接续上次学习的 AI 伙伴。用户在 Web 学习空间建立目标，结合真实知乎来源学完一个阶段，下次打开时，看山记得上次学到哪里。Electron 桌面端复用同一套界面。

**当前进度为工程骨架。** 首页展示原始刘看山待机动画，并通过真实请求检测 Go API 与 SQLite 的连接。Go 启动时会建立数据库。学习规划、知乎检索、AI 对话、记忆管理和 XP 已定义数据结构与接口，等待业务实现。桌面端目前提供开发窗口。

## 本地启动

准备 Node.js 22.12+、npm 和 Go 1.25+。在项目根目录执行：

```sh
npm ci
npm run dev:api
```

保持 API 运行，另开终端，在同一目录执行：

```sh
npm run dev:web
```

打开 [本地学习空间](http://127.0.0.1:5173)，底部应显示“学习服务已连接”。可以单独访问 [API 健康检查](http://127.0.0.1:18080/api/v1/health)，成功结果为 `{"status":"ok"}`。当前启动路径只依赖本地数据库。

要体验桌面窗口，在 Web 与 API 运行时另开终端执行 `npm run dev:desktop`。首次启动 Electron 时需要下载对应平台的运行时。

| 配置 | 默认值 | 作用 |
| --- | --- | --- |
| `HTTP_ADDR` | `127.0.0.1:18080` | 本地 Go 监听地址 |
| `API_PROXY_TARGET` | `http://127.0.0.1:18080` | Vite 开发代理目标；修改 API 地址时同步设置 |
| `SQLITE_PATH` | `data/kanshan.db` | 相对 API 进程工作目录；用根脚本启动时位于 `server/api/data/` |
| `WEB_PORT` | `8088` | Compose 的本机 Web 端口 |
| `LEARNING_DATA_SOURCE` | `learning-data` | Compose 的 SQLite 存储。默认使用命名卷，也可指定对容器用户 UID 10001 可写的宿主机绝对目录 |

### 用 Docker 启动同源环境

```sh
docker compose up --build -d
```

访问 [Compose 学习空间](http://127.0.0.1:8088)。Nginx 提供 Web 静态文件和 `/api/` 代理。Compose 默认将 SQLite 写入 `learning-data` 命名卷，本工作区的本地 `.env` 已选择 `server/api/data/compose/`。运行 `docker compose down` 可停止服务并保留数据。公网演示时将 HTTPS 入口反向代理到这个 Web 端口。

若 Docker Desktop 的数据盘提示 `database or disk is full`，且 Mac 本机磁盘仍有空间，可以把 SQLite 保存在项目的本地数据目录。后续启动时沿用同一目录。

```sh
mkdir -p server/api/data/compose
LEARNING_DATA_SOURCE="$PWD/server/api/data/compose" docker compose up --build -d
```

## 工程地图

| 位置 | 用途 |
| --- | --- |
| [apps/web](apps/web/) | React + Vite + TypeScript 学习空间 |
| [apps/desktop](apps/desktop/) | Electron 主进程与本地 Web 窗口 |
| [server/api](server/api/) | Go + Gin 服务、SQLite 仓储与 [初始迁移](server/api/migrations/001_initial.sql) |
| [packages/shared](packages/shared/) | Web、桌面与 Go 共用的 [HTTP / SSE 契约](packages/shared/openapi.yaml) |
| [deploy](deploy/) | 容器构建和 Nginx 同源代理 |
| [知乎接入资料](skills/zhihu/SKILL.md) 与 [刘看山素材](assets/liu-kanshan/) | 随项目提供的官方能力说明、动作素材与角色参考图 |

## 开发入口

1. 阅读 [产品需求与开发顺序](docs/PRD.md)，确认第一条验收路径。
2. 按 [系统架构](docs/ARCHITECTURE.md) 和 [接口契约](packages/shared/openapi.yaml) 开发服务端，前端按 [页面任务清单](docs/WEB-TASKS.md) 同步接入。
3. 使用 [三分钟演示与回归脚本](docs/DEMO.md) 验收真实搜索、流式教学和跨次恢复。

本地检查可运行 `npm run build:web` 和 `npm run test:api`。前者包含类型检查，后者覆盖数据库迁移、重启后的归属约束与 XP 去重。
