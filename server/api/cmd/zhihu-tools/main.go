package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"kanshan.local/api/internal/envfile"
	"kanshan.local/api/internal/zhihu"
)

type toolInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Input       string   `json:"input_example"`
	Models      []string `json:"models,omitempty"`
	File        bool     `json:"requires_file,omitempty"`
}

var tools = []toolInfo{
	{"zhida", "知乎直答，可使用 --stream 返回逐段 JSON", `{"messages":[{"role":"user","content":"解释 Channel"}]}`, []string{"zhida-fast-1p5", "zhida-thinking-1p5", "zhida-agent"}, false},
	{"search_zhihu", "搜索知乎原始内容", `{"query":"Go 并发","count":5}`, nil, false},
	{"search_global", "全网搜索", `{"query":"Go documentation","count":5,"search_db":"all"}`, nil, false},
	{"hot_topics", "知乎热榜", `{"limit":10}`, nil, false},
	{"recommend_questions", "按主题推荐问题；省略 query 时按当前账号画像推荐", `{"query":"Go","count":5}`, nil, false},
	{"question_answers", "获取问题下的回答摘要", `{"question_url":"https://www.zhihu.com/question/123","offset":0,"limit":20}`, nil, false},
	{"quota", "查询指定能力组的当日额度", `{"api_ids":["zhida_openai","tools","knowledge"]}`, nil, false},
	{"knowledge_bases", "列出当前账号可用知识库", `{"scope":"all"}`, nil, false},
	{"knowledge_items", "分页读取知识库内容", `{"base_id":"7526139256098382426","limit":20}`, nil, false},
	{"search_knowledge", "在知识库中检索文档片段", `{"query":"退款规则","recall_scopes":["personal"],"limit":5}`, nil, false},
	{"upload_pdf", "上传 PDF，取得用于解析任务的文件 ID", `{}`, nil, true},
	{"create_pdf_task", "创建 PDF 解析任务", `{"file_id":"file_example","idempotency_key":"pdf-request-1"}`, nil, false},
	{"pdf_task", "查询一次 PDF 解析任务状态", `{"task_id":"pdf_example"}`, nil, false},
	{"create_ppt_task", "将知乎回答或文章生成 PPT", `{"resource_url":"https://zhuanlan.zhihu.com/p/123","num_pages":12,"idempotency_key":"ppt-request-1"}`, nil, false},
	{"ppt_task", "查询一次 PPT 生成任务状态", `{"task_id":"ppt_example"}`, nil, false},
	{"upload_knowledge_file", "上传文件到指定或默认知识库", `{"base_id":"7526139256098382426"}`, nil, true},
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func loadEnvFile(path string) error {
	return envfile.Load(path, func(key string) bool { return strings.HasPrefix(key, "ZHIHU_") })
}

func run(ctx context.Context, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("zhihu-tools", flag.ContinueOnError)
	flags.SetOutput(errOut)
	envFile := flags.String("env-file", "", "加载本地配置文件中的 ZHIHU_*，系统环境变量优先")
	flags.Usage = func() {
		fmt.Fprintln(errOut, "用法：zhihu-tools [-env-file .env] [list] 或 call <tool> [--input JSON] [--file path] [--stream]")
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *envFile != "" {
		if err := loadEnvFile(*envFile); err != nil {
			return err
		}
	}
	client, err := zhihu.FromEnv()
	if err != nil {
		return err
	}
	command := flags.Args()
	if len(command) == 0 || (len(command) == 1 && command[0] == "list") {
		return json.NewEncoder(out).Encode(struct {
			Config any        `json:"config"`
			Tools  []toolInfo `json:"tools"`
		}{client.Summary(), tools})
	}
	if len(command) < 2 || command[0] != "call" {
		flags.Usage()
		return errors.New("请使用 list 或 call <tool>。")
	}
	var selected *toolInfo
	for i := range tools {
		if tools[i].Name == command[1] {
			selected = &tools[i]
			break
		}
	}
	if selected == nil {
		return errors.New("未知工具，请运行 list 查看工具目录。")
	}
	callFlags := flag.NewFlagSet("call "+selected.Name, flag.ContinueOnError)
	callFlags.SetOutput(errOut)
	input := callFlags.String("input", "{}", "工具目录中对应的 JSON 参数")
	file := callFlags.String("file", "", "明确指定本次上传的单个文件")
	stream := callFlags.Bool("stream", false, "逐段输出直答的 JSON 响应")
	if err := callFlags.Parse(command[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if len(callFlags.Args()) > 0 {
		return errors.New("存在无法识别的命令参数。")
	}
	if selected.File != (*file != "") {
		return errors.New("上传工具需要 --file，其他工具请省略该参数。")
	}
	if *stream && selected.Name != "zhida" {
		return errors.New("--stream 适用于 zhida 工具。")
	}
	result, err := callTool(ctx, client, selected.Name, *input, *file, *stream, out)
	if err != nil {
		return err
	}
	if *stream {
		return nil
	}
	return json.NewEncoder(out).Encode(result)
}

func decodeInput(input string, value any) error {
	if len(input) > 1<<20 || !strings.HasPrefix(strings.TrimSpace(input), "{") {
		return errors.New("输入应为单个 JSON 对象，字段请参照 list。")
	}
	decoder := json.NewDecoder(strings.NewReader(input))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return errors.New("JSON 参数无效，字段请参照 list。")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("输入应为单个 JSON 对象。")
	}
	return nil
}
