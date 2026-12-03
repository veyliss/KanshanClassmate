# 知乎工具模块

服务端模块位于 `server/api/internal/zhihu/`，命令入口位于 `server/api/cmd/zhihu-tools/`。模块读取同一份配置，为每次请求添加 Bearer Access Secret 与秒级时间戳。地址和模型配置来自 [环境变量示例](../.env.example)。

## 配置

在项目根目录 `.env` 中设置以下配置。已有的 Access Secret 与数据库配置继续使用。

```dotenv
ZHIHU_ACCESS_SECRET=填写知乎个人中心的AccessSecret
ZHIHU_BASE_URL=https://developer.zhihu.com
ZHIHU_ZHIDA_MODEL=zhida-fast-1p5
ZHIHU_TIMEOUT=90s
ZHIHU_UPLOAD_TIMEOUT=200s
```

`ZHIHU_BASE_URL` 使用开放平台根地址，也支持反向代理的路径前缀。旧配置的 `/api/v1/content` 后缀会在公共客户端中兼容处理。命令的 `-env-file` 仅加载 `ZHIHU_*` 配置，已导出的环境变量优先。配置摘要返回是否已配置凭证。实际可用能力由账号授权和额度决定，首次使用知识库需要按官方说明完成初始化。[鉴权说明](https://developer.zhihu.com/docs?key=authorization)、[知识库检索说明](https://developer.zhihu.com/docs?key=knowledge_search)

## 工具目录

| 命令名 | Go 方法 | 用途 |
| --- | --- | --- |
| `zhida` | `Chat` / `ChatStream` | 同步或流式直答 |
| `search_zhihu` | `SearchZhihu` | 知乎原始内容 |
| `search_global` | `SearchGlobal` | 全网检索和过滤 |
| `hot_topics` | `HotTopics` | 知乎热榜 |
| `recommend_questions` | `RecommendQuestions` | 画像或主题问题推荐 |
| `question_answers` | `QuestionAnswers` | 问题下的回答摘要与分页 |
| `quota` | `Quota` | 当日能力额度 |
| `knowledge_bases` | `KnowledgeBases` | 可用知识库 |
| `knowledge_items` | `KnowledgeItems` | 知识库内容与游标 |
| `search_knowledge` | `SearchKnowledge` | RAG 文档片段 |
| `upload_knowledge_file` | `UploadKnowledgeFile` | 上传指定文件到知识库 |
| `upload_pdf` | `UploadPDF` | 上传用于解析的 PDF |
| `create_pdf_task` | `CreatePDFTask` | 创建解析任务 |
| `pdf_task` | `PDFTask` | 查询解析进度和结果链接 |
| `create_ppt_task` | `CreatePPTTask` | 从知乎回答或文章生成 PPT |
| `ppt_task` | `PPTTask` | 查询生成进度和结果链接 |

### 离线查看配置和参数

在项目根目录运行。工具列表包含每项工具的参数示例，列表操作在本地完成。

```sh
npm run zhihu:tools -- -env-file ../../.env list
```

使用 Docker 时，工具命令已打包在 API 镜像中，从 Compose 环境读取配置：

```sh
docker compose exec api zhihu-tools list
```

### 直答

默认档位为 `zhida-fast-1p5`。调用时可通过 `model` 选择 `zhida-thinking-1p5` 或 `zhida-agent`。官方保证请求的 `model`、`messages`、`stream` 字段，快速与深度思考档位支持上下文。SDK 原样保留 `content` 和 `reasoning_content`，流式命令逐行输出 JSON chunk。[直答文档](https://developer.zhihu.com/docs?key=zhida)

```sh
npm run zhihu:tools -- -env-file ../../.env call zhida --input '{"model":"zhida-thinking-1p5","messages":[{"role":"user","content":"解释 Go Channel 的阻塞行为"}]}' --stream
```

### 探索页

打开「探索」查看知乎热榜。榜单读取最多 10 条，按上游排名显示，成功结果缓存 5 分钟。点击「设为学习目标」会带入现有目标表单，确认后生成学习路径。[知乎热榜文档](https://developer.zhihu.com/docs?key=hot_list)

从探索页进入「知乎直答」即可单独提问。页面流式显示正文并标明「由知乎直答生成」，可停止或重试。直答使用 `ZHIHU_ZHIDA_MODEL` 和 `ZHIHU_TIMEOUT`。恢复真实联调时，可用 `quota` 工具查询 `hot_list` 与 `zhida_openai` 的额度。[直答文档](https://developer.zhihu.com/docs?key=zhida) · [额度查询文档](https://developer.zhihu.com/docs?key=quota)

### 检索与知识库

```sh
npm run zhihu:tools -- -env-file ../../.env call search_zhihu --input '{"query":"Go Channel","count":5}'
npm run zhihu:tools -- -env-file ../../.env call search_knowledge --input '{"query":"学习资料","recall_scopes":["personal"],"limit":5}'
npm run zhihu:tools -- -env-file ../../.env call quota --input '{"api_ids":["zhida_openai","knowledge","tools"]}'
```

知识库 ID 使用字符串传递。分页由调用方按 `HasMore/NextCursor` 或 `Paging.IsEnd/NextOffset` 显式推进，RAG 片段保留文档内的原始顺序。

### 学习阶段的知乎问题与专题库

在学习阶段打开「知乎问题」，可以查看按当前目标和阶段推荐的问题。展开某个问题才读取回答摘要，点击「加载更多回答」按知乎返回的下一页偏移量继续。问题与回答的原文链接保留溯源参数。[问题回答文档](https://developer.zhihu.com/docs?key=question_answers)

专题库可通过服务端环境变量 `ZHIHU_TEACHING_KNOWLEDGE_BASES` 关联学习主题。用 `knowledge_bases` 查找库 ID，填写允许本应用学习者读取的库。

```dotenv
ZHIHU_TEACHING_KNOWLEDGE_BASES='[{"id":"123","name":"Go 并发专题","keywords":["Go 并发","Channel","goroutine"]}]'
```

每个库需要唯一的数字字符串 ID、展示名称，以及至少一个主题关键词。目标或阶段命中关键词时，本轮教学在匹配的库中检索，最多请求 4 条文档资料。未填写配置时使用公开检索。教学引用编号与参考资料列表对应，每条知识库资料带库名、文档名和摘录。资料包含有效的 HTTPS 原文时，学习者可以直接打开原文。[知识库检索说明](https://developer.zhihu.com/docs?key=knowledge_search)

上传自己整理的公开资料时，可以在相应库的 `document_urls` 中关联已核实的 HTTPS 原文。映射用知乎返回的 `RecallContentID` 匹配文件，例如 `"document_urls":{"doc-example":"https://go.dev/ref/spec#Channel_types"}`。

### 文件和异步任务

`--file` 指定单个本地文件。上传结果中的文件 ID 用于后续显式创建任务。任务创建可传稳定的 `idempotency_key`，重试同次操作时沿用同一个键。工具模块提供单次查询，任务状态、进度、失败信息和有时效的下载地址由响应返回。[PDF 文档](https://developer.zhihu.com/docs?key=pdf_parse)、[PPT 文档](https://developer.zhihu.com/docs?key=ppt_generation)

```sh
npm run zhihu:tools -- -env-file ../../.env call upload_pdf --file /绝对路径/资料.pdf
npm run zhihu:tools -- -env-file ../../.env call create_pdf_task --input '{"file_id":"上一步返回的file_id","idempotency_key":"pdf-request-1"}'
npm run zhihu:tools -- -env-file ../../.env call pdf_task --input '{"task_id":"返回的task_id"}'
npm run zhihu:tools -- -env-file ../../.env call create_ppt_task --input '{"resource_url":"https://zhuanlan.zhihu.com/p/123","num_pages":12,"idempotency_key":"ppt-request-1"}'
```

上传与任务创建的失败结果交给调用方判断，尤其知识库同步上传可能在连接超时后继续处理。可先查询知识库内容核对结果。SDK 保留业务错误码，区分认证、限流、额度、幂等冲突、任务处理中与解析失败。

## 在服务端复用

```go
client, err := zhihu.FromEnv()
if err != nil {
    return err
}
answer, err := client.Chat(ctx, zhihu.ChatRequest{
    Model: zhihu.ModelFast,
    Messages: []zhihu.Message{{Role: "user", Content: "解释 Channel"}},
})
```

教学流程复用此模块进行知乎站内搜索，按需补搜全网，并在命中配置的主题时并行检索专题库。公开检索与专题库共享 15 秒预算，专题库最多等待 6 秒。独立工具使用 `ZHIHU_TIMEOUT` 和 `ZHIHU_UPLOAD_TIMEOUT`。学习目标规划和流式教学使用独立配置的 DeepSeek 或其他兼容模型。探索页和工具入口都可以按需调用知乎直答。[模型与知乎配置](../README.md#模型与知乎配置)

本地模拟和真实账号的验收结果记录在项目计划中。[知乎接入计划与验收](../plans/ZHIHU-TOOLS.md)
