package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"wx_channel/internal/services"
)

var (
	batch_accounts_file            string
	batch_accounts_download_dir    string
	batch_accounts_existing_action string
	batch_accounts_max_videos      int
	batch_accounts_sequential      bool
	batch_accounts_no_wait         bool
	batch_accounts_api             string
)

var batch_accounts_cmd = &cobra.Command{
	Use:     "batch",
	Aliases: []string{"batch-accounts"},
	Short:   "按文本文件批量下载多个视频号账号",
	Long: "读取一个每行一个视频号账号昵称（或 @finder username）的文本文件，" +
		"通过已运行的下载器依次获取每个账号的视频并创建下载任务。" +
		"运行前请先启动下载器并在微信中打开任意视频号页面。",
	RunE: func(cmd *cobra.Command, args []string) error {
		text, err := read_batch_accounts_text(batch_accounts_file, args)
		if err != nil {
			return err
		}
		if strings.TrimSpace(text) == "" {
			return fmt.Errorf("账号列表不能为空，请使用 --file 指定文本文件或直接传入账号")
		}
		api_base := resolve_batch_accounts_api_base(batch_accounts_api)
		sequential := batch_accounts_sequential
		request := services.WXChannelsAccountBatchRequest{
			Text:                text,
			DownloadDir:         batch_accounts_download_dir,
			ExistingAction:      batch_accounts_existing_action,
			Sequential:          &sequential,
			MaxVideosPerAccount: batch_accounts_max_videos,
		}
		job, err := create_account_batch_job(api_base, request)
		if err != nil {
			return err
		}
		fmt.Printf("批量下载任务已创建: %s（共 %d 个账号）\n", job.ID, len(job.Accounts))
		if batch_accounts_no_wait {
			return nil
		}

		last_signature := ""
		for {
			current, err := get_account_batch_job(api_base, job.ID)
			if err != nil {
				return err
			}
			signature := account_batch_signature(current)
			if signature != last_signature {
				print_account_batch_progress(current)
				last_signature = signature
			}
			if !account_batch_job_active(current.Status) {
				print_account_batch_summary(current)
				if current.Status != services.AccountBatchJobStatusCompleted {
					return fmt.Errorf("批量下载任务结束，状态: %s", current.Status)
				}
				return nil
			}
			time.Sleep(time.Second)
		}
	},
}

func init() {
	batch_accounts_cmd.Flags().StringVarP(&batch_accounts_file, "file", "f", "", "账号列表文本文件路径，每行一个账号；使用 - 从标准输入读取")
	batch_accounts_cmd.Flags().StringVar(&batch_accounts_download_dir, "download-dir", "", "可选下载目录，留空使用应用配置")
	batch_accounts_cmd.Flags().StringVar(&batch_accounts_existing_action, "existing-action", "skip", "遇到已存在任务时的处理方式: skip、duplicate、overwrite、error")
	batch_accounts_cmd.Flags().IntVar(&batch_accounts_max_videos, "max-videos", 0, "每个账号最多下载的视频数量，0 表示不限制")
	batch_accounts_cmd.Flags().BoolVar(&batch_accounts_sequential, "sequential", true, "每个账号的任务下载完成后再处理下一个账号")
	batch_accounts_cmd.Flags().BoolVar(&batch_accounts_no_wait, "no-wait", false, "只创建任务，不等待进度")
	batch_accounts_cmd.Flags().StringVar(&batch_accounts_api, "api", "", "运行中的本地 API 地址，留空使用配置中的 api.hostname/api.port")
	root_cmd.AddCommand(batch_accounts_cmd)
}

func read_batch_accounts_text(file_path string, args []string) (string, error) {
	if strings.TrimSpace(file_path) != "" {
		var data []byte
		var err error
		if strings.TrimSpace(file_path) == "-" {
			data, err = io.ReadAll(os.Stdin)
		} else {
			data, err = os.ReadFile(file_path)
		}
		if err != nil {
			return "", fmt.Errorf("读取账号文本失败: %w", err)
		}
		return string(data), nil
	}
	if len(args) > 0 {
		return strings.Join(args, "\n"), nil
	}
	return "", nil
}

func resolve_batch_accounts_api_base(override string) string {
	if base := strings.TrimRight(strings.TrimSpace(override), "/"); base != "" {
		return base
	}
	protocol := "http"
	hostname := "127.0.0.1"
	port := 2022
	if Cfg != nil {
		if value := strings.TrimSpace(Cfg.GetString("api.protocol")); value != "" {
			protocol = value
		}
		if value := strings.TrimSpace(Cfg.GetString("api.hostname")); value != "" {
			hostname = value
		}
		if value := Cfg.GetInt("api.port"); value > 0 {
			port = value
		}
	}
	return fmt.Sprintf("%s://%s:%d", protocol, hostname, port)
}

type account_batch_api_response struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func read_account_batch_api_response(response *http.Response) (json.RawMessage, error) {
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("读取 API 响应失败: %w", err)
	}
	var envelope account_batch_api_response
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("解析 API 响应失败: %w (HTTP %d)", err, response.StatusCode)
	}
	if envelope.Code != 0 {
		message := strings.TrimSpace(envelope.Msg)
		if message == "" {
			message = fmt.Sprintf("API 返回错误码 %d", envelope.Code)
		}
		return nil, fmt.Errorf("%s", message)
	}
	return envelope.Data, nil
}

func create_account_batch_job(api_base string, request services.WXChannelsAccountBatchRequest) (*services.WXChannelsAccountBatchJob, error) {
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 15 * time.Second}
	response, err := client.Post(api_base+"/api/v1/wxchannels/account_batch/jobs", "application/json", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("连接本地下载器失败，请确认下载器正在运行（%s）: %w", api_base, err)
	}
	data, err := read_account_batch_api_response(response)
	if err != nil {
		return nil, err
	}
	var job services.WXChannelsAccountBatchJob
	if err := json.Unmarshal(data, &job); err != nil {
		return nil, fmt.Errorf("解析批量下载任务失败: %w", err)
	}
	return &job, nil
}

func get_account_batch_job(api_base string, job_id string) (*services.WXChannelsAccountBatchJob, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	response, err := client.Get(api_base + "/api/v1/wxchannels/account_batch/jobs/" + job_id)
	if err != nil {
		return nil, fmt.Errorf("获取批量下载任务失败: %w", err)
	}
	data, err := read_account_batch_api_response(response)
	if err != nil {
		return nil, err
	}
	var job services.WXChannelsAccountBatchJob
	if err := json.Unmarshal(data, &job); err != nil {
		return nil, fmt.Errorf("解析批量下载任务失败: %w", err)
	}
	return &job, nil
}

func account_batch_job_active(status string) bool {
	return status == services.AccountBatchJobStatusPending || status == services.AccountBatchJobStatusRunning
}

func account_batch_signature(job *services.WXChannelsAccountBatchJob) string {
	if job == nil {
		return ""
	}
	parts := []string{job.Status, fmt.Sprintf("idx:%d", job.CurrentIndex)}
	for _, account := range job.Accounts {
		parts = append(parts, fmt.Sprintf("%s:%s:%s:%d:%d", account.Input, account.Status, account.Stage, account.Total, account.Created))
	}
	return strings.Join(parts, "|")
}

func print_account_batch_progress(job *services.WXChannelsAccountBatchJob) {
	if job == nil {
		return
	}
	fmt.Printf("[%s] 账号 %d/%d\n", job.Status, job.CurrentIndex+1, len(job.Accounts))
	for index, account := range job.Accounts {
		marker := " "
		if index == job.CurrentIndex && account_batch_job_active(job.Status) {
			marker = ">"
		}
		display := account.Nickname
		if display == "" {
			display = account.Input
		}
		line := fmt.Sprintf(" %s %s [%s]", marker, display, account.Status)
		if account.Stage != "" {
			line += " " + account.Stage
		}
		if account.Total > 0 {
			line += fmt.Sprintf(" 视频:%d 新任务:%d 跳过:%d 失败:%d", account.Total, account.Created, account.Skipped, account.Failed)
		}
		if account.Error != "" {
			line += " 错误:" + account.Error
		}
		fmt.Println(line)
	}
}

func print_account_batch_summary(job *services.WXChannelsAccountBatchJob) {
	if job == nil {
		return
	}
	completed, failed, cancelled, skipped, created := 0, 0, 0, 0, 0
	for _, account := range job.Accounts {
		switch account.Status {
		case services.AccountBatchAccountStatusCompleted:
			completed++
		case services.AccountBatchAccountStatusFailed:
			failed++
		case services.AccountBatchAccountStatusCancelled:
			cancelled++
		}
		created += account.Created
		skipped += account.Skipped
	}
	fmt.Printf("批量下载结束: 状态=%s 完成账号=%d 失败账号=%d 取消账号=%d 新建任务=%d 跳过=%d\n", job.Status, completed, failed, cancelled, created, skipped)
	for _, account := range job.Accounts {
		if account.Error != "" {
			display := account.Nickname
			if display == "" {
				display = account.Input
			}
			fmt.Printf("  - %s: %s\n", display, account.Error)
		}
	}
}
