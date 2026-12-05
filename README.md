# 看山同学

一个能接续上次学习的 AI 伙伴。用户在 Web 学习空间建立目标，看山结合检索到的资料讲解，下次打开时接续上次的学习进度。Electron 桌面端复用同一套界面。

**学习闭环已完成本地验收。** Web 按目标规划阶段，支持从问题开启多层分支，以及为长期目标继续规划下一段。学习空间提供流式教学、原文来源、学习进度、XP 和记忆管理。Electron 提供透明置顶桌宠、拖拽及快捷面板。[本地开发计划与验收记录](plans/README.md)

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

打开 [本地学习空间](http://127.0.0.1:5173) 创建学习目标。可以单独访问 [API 健康检查](http://127.0.0.1:18080/api/v1/health)，成功结果为 `{"status":"ok"}`。会话与历史可直接读取，规划和教学需要模型配置。

要体验桌面伙伴，在 Web 与 API 运行时另开终端执行 `npm run dev:desktop`。点击角色展开或收起快捷面板，按住角色拖动即可移动桌宠。使用 Compose 的 Web 时执行 `DESKTOP_WEB_URL=http://127.0.0.1:8088 npm run dev:desktop`。首次启动 Electron 时需要下载对应平台的运行时。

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


### 模型与知乎配置

教学优先使用知乎站内搜索，资料不足或需要官方文档时补搜全网。参考资料按原文域名标记来源。将知乎 Access Secret 配置到本机 `.env` 的 `ZHIHU_ACCESS_SECRET`。[官方授权手册](https://developer.zhihu.com/docs?key=authorization)

直答、知识库、PDF/PPT 等能力已封装为可配置的 [知乎工具模块](docs/ZHIHU-TOOLS.md)，提供 16 个命令入口。配置检查与工具列表可运行 `npm run zhihu:tools -- -env-file ../../.env list`。

在项目根目录的 `.env` 中填入 `DEEPSEEK_API_KEY`，看山就会使用 DeepSeek 官方的 `deepseek-flash` 生成学习计划和流式讲解。规划请求使用 JSON 输出，教学请求逐段返回正文。两者都使用非思考模式。可通过 `DEEPSEEK_MODEL` 指定其他受支持的模型。[申请 API Key](https://platform.deepseek.com/api_keys) · [DeepSeek 官方接口文档](https://api-docs.deepseek.com/zh-cn/)

`npm run dev:api` 和 Compose 的 API 服务都读取根目录的 `.env`，已导出的同名环境变量优先。首次使用可参考 [.env.example](.env.example)。修改后重启本地 API，或运行 `docker compose up -d --build api`。使用其他兼容服务时，留空 `DEEPSEEK_API_KEY` 并设置 `LLM_BASE_URL`、`LLM_API_KEY` 和 `LLM_MODEL`。

公网 HTTPS 部署设置 `COOKIE_SECURE=true`，匿名会话以 HttpOnly Cookie 保留 30 天。阶段完成固定获得 10 XP，同一阶段只奖励一次。记忆删除会令后续教学跳过删除前的对话上下文，历史仍能在学习空间查看。

## 桌面内测包

在 GitHub Actions 手动运行 **Desktop internal builds**，下载 Windows x64 `.exe` 或 Apple Silicon `.dmg` 构建产物。可填写可选的 `web_url`，或通过仓库变量 `DESKTOP_DEFAULT_WEB_URL` 配置默认 HTTPS 地址。macOS 内测包使用临时签名，Windows 内测包使用未签名的安装器。

首次打开时，如果包内没有默认地址，会提示填写学习空间地址。也可以在系统托盘的「学习空间地址…」中修改。远程服务使用 HTTPS，本机 Compose 使用 `http://127.0.0.1:8088`。连接成功后会保存地址。开发调试可用 `DESKTOP_WEB_URL` 临时覆盖。

本地安装依赖后，可在对应平台构建。产物保存在 `apps/desktop/dist/`。需要预填地址时，可在构建环境设置 `DESKTOP_DEFAULT_WEB_URL`。

```sh
npm run package:desktop -- --mac --arm64
npm run package:desktop -- --win --x64
```

### 生成 Release 草稿

将要发布的提交推送到 GitHub 后，再推送一个 `v` 开头的版本标签。例如用 `v0.1.1-beta.1` 构建首个预发布版本。

```sh
git tag -a v0.1.1-beta.1 -m "看山同学 v0.1.1-beta.1"
git push origin v0.1.1-beta.1
```

工作流使用标签中的版本号构建 Windows x64 和 Apple Silicon 安装包。标签构建默认预填 `https://kanshan.isno.top`，也可以用仓库变量 `DESKTOP_DEFAULT_WEB_URL` 覆盖。两个构建都成功后，安装包会进入同一个 Release 草稿。带预发布后缀的标签会标为 Pre-release，确认草稿中的两个安装包和版本说明后再发布。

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

1. 从本地 [开发计划](plans/README.md) 查看各阶段任务、依赖与验收状态。
2. 按 [系统架构](docs/ARCHITECTURE.md) 和 [接口契约](packages/shared/openapi.yaml) 开发服务端，前端按 [页面任务清单](plans/WEB-TASKS.md) 同步接入。
3. 使用 [三分钟演示与回归脚本](docs/DEMO.md) 验收真实搜索、流式教学和跨次恢复。

本地检查可运行 `npm run build:web`、`npm run test:web` 和 `npm run test:api`。Web 构建包含类型检查，Web 测试覆盖教学流程图解析与不完整内容回退，API 测试覆盖数据库迁移、重启后的归属约束与 XP 去重。

## 许可证

MIT 许可证仅适用于本仓库的原创代码。[许可证全文](LICENSE)

刘看山原图由知乎提供，衍生图基于刘看山形象通过 GPT 生成。根据知乎赛事方的回复，原图和衍生图可在比赛期间随参赛项目公开发布，比赛结束后禁止商用。

知乎黑客松 S3 于 2026 年 12 月 5 日开幕，12 月 19 日举行决赛路演。[官方赛程](https://hackathon-s3.event.zhihu.com/)
