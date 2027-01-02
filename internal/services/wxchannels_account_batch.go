package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/rs/zerolog"

	"wx_channel/internal/adapter"
	"wx_channel/internal/database/model"
	"wx_channel/pkg/scraper/wxchannels"
)

// WXChannels account batch job statuses.
const (
	AccountBatchJobStatusPending   = "pending"
	AccountBatchJobStatusRunning   = "running"
	AccountBatchJobStatusCompleted = "completed"
	AccountBatchJobStatusFailed    = "failed"
	AccountBatchJobStatusCancelled = "cancelled"
)

// WXChannels account batch per-account statuses.
const (
	AccountBatchAccountStatusPending   = "pending"
	AccountBatchAccountStatusRunning   = "running"
	AccountBatchAccountStatusCompleted = "completed"
	AccountBatchAccountStatusFailed    = "failed"
	AccountBatchAccountStatusCancelled = "cancelled"
)

// WXChannels account batch account stages.
const (
	AccountBatchStageResolving   = "resolving"
	AccountBatchStageListing     = "listing"
	AccountBatchStageDownloading = "downloading"
)

const (
	download_task_status_batch_size       = 500
	default_account_batch_retention_limit = 20
	default_account_batch_page_interval   = time.Second
	default_account_batch_wait_interval   = time.Second
	default_account_batch_max_pages       = 500
	default_account_batch_max_errors      = 10
)

// WXChannelsAccountBatchRequest is the request for creating a multi-account
// wxchannels batch download job. Accounts may be supplied as a line-delimited
// Text block and/or an Accounts slice.
type WXChannelsAccountBatchRequest struct {
	Accounts            []string `json:"accounts"`
	Text                string   `json:"text"`
	DownloadDir         string   `json:"download_dir"`
	ExistingAction      string   `json:"existing_action"`
	Sequential          *bool    `json:"sequential"`
	MaxVideosPerAccount int      `json:"max_videos_per_account"`
}

// WXChannelsAccountBatchAccount is the per-account progress snapshot.
type WXChannelsAccountBatchAccount struct {
	Input         string   `json:"input"`
	Nickname      string   `json:"nickname,omitempty"`
	Username      string   `json:"username,omitempty"`
	Status        string   `json:"status"`
	Stage         string   `json:"stage,omitempty"`
	Error         string   `json:"error,omitempty"`
	Total         int      `json:"total"`
	Created       int      `json:"created"`
	Skipped       int      `json:"skipped"`
	Failed        int      `json:"failed"`
	TaskIDs       []int    `json:"task_ids,omitempty"`
	FinishedTasks int      `json:"finished_tasks"`
	FailedTasks   int      `json:"failed_tasks"`
	Errors        []string `json:"errors,omitempty"`
	StartedAt     int64    `json:"started_at,omitempty"`
	FinishedAt    int64    `json:"finished_at,omitempty"`
}

// WXChannelsAccountBatchJob is the public job snapshot returned by the API.
type WXChannelsAccountBatchJob struct {
	ID                  string                          `json:"id"`
	Status              string                          `json:"status"`
	Sequential          bool                            `json:"sequential"`
	ExistingAction      string                          `json:"existing_action"`
	DownloadDir         string                          `json:"download_dir,omitempty"`
	MaxVideosPerAccount int                             `json:"max_videos_per_account,omitempty"`
	CurrentIndex        int                             `json:"current_index"`
	Accounts            []WXChannelsAccountBatchAccount `json:"accounts"`
	Error               string                          `json:"error,omitempty"`
	CreatedAt           int64                           `json:"created_at"`
	UpdatedAt           int64                           `json:"updated_at"`
	StartedAt           int64                           `json:"started_at,omitempty"`
	FinishedAt          int64                           `json:"finished_at,omitempty"`
}

type wxchannels_account_batch_job_state struct {
	id                     string
	status                 string
	sequential             bool
	existing_action        string
	download_dir           string
	max_videos_per_account int
	current_index          int
	accounts               []WXChannelsAccountBatchAccount
	error_message          string
	created_at             int64
	updated_at             int64
	started_at             int64
	finished_at            int64
	cancel                 context.CancelFunc
}

// wxchannels_account_batch_source is the browser-backed wxchannels runtime
// capability required to resolve accounts and list their feeds.
type wxchannels_account_batch_source interface {
	SearchChannelsContact(keyword string, next_marker string) (json.RawMessage, error)
	FetchChannelsFeedListOfContact(username string, next_marker string) (json.RawMessage, error)
}

// wxchannels_account_batch_task_manager abstracts download task creation and
// status observation so the batch worker can be tested without a database.
type wxchannels_account_batch_task_manager interface {
	CreateTask(body CreateDownloadTaskBody) (*CreateTaskResult, error)
	TaskStatuses(task_ids []int) (map[int]int, error)
}

type wxchannels_account_batch_task_manager_impl struct {
	service *DownloadTaskService
}

func (m *wxchannels_account_batch_task_manager_impl) CreateTask(body CreateDownloadTaskBody) (*CreateTaskResult, error) {
	if m == nil || m.service == nil {
		return nil, fmt.Errorf("下载任务服务未初始化")
	}
	return m.service.CreateTask(body)
}

func (m *wxchannels_account_batch_task_manager_impl) TaskStatuses(task_ids []int) (map[int]int, error) {
	if m == nil || m.service == nil {
		return nil, fmt.Errorf("下载任务服务未初始化")
	}
	return m.service.TaskStatuses(task_ids)
}

// WXChannelsAccountBatchService owns in-memory multi-account wxchannels batch
// download jobs. Only one job runs at a time; completed jobs are retained up to
// a bounded limit for progress inspection.
type WXChannelsAccountBatchService struct {
	mu            sync.Mutex
	jobs          map[string]*wxchannels_account_batch_job_state
	order         []string
	retention     int
	source        wxchannels_account_batch_source
	tasks         wxchannels_account_batch_task_manager
	logger        zerolog.Logger
	sequence      atomic.Uint64
	page_interval time.Duration
	wait_interval time.Duration
}

func NewWXChannelsAccountBatchService(download_tasks *DownloadTaskService, parent_loggers ...*zerolog.Logger) *WXChannelsAccountBatchService {
	logger := zerolog.Nop()
	if len(parent_loggers) > 0 && parent_loggers[0] != nil {
		logger = parent_loggers[0].With().Str("component", "wxchannels_account_batch").Logger()
	}
	service := &WXChannelsAccountBatchService{
		jobs:          make(map[string]*wxchannels_account_batch_job_state),
		retention:     default_account_batch_retention_limit,
		logger:        logger,
		page_interval: default_account_batch_page_interval,
		wait_interval: default_account_batch_wait_interval,
	}
	if download_tasks != nil {
		service.tasks = &wxchannels_account_batch_task_manager_impl{service: download_tasks}
	}
	return service
}

// resolve_source returns the injected source when present, otherwise the
// currently registered wxchannels adapter runtime.
func (s *WXChannelsAccountBatchService) resolve_source() (wxchannels_account_batch_source, error) {
	s.mu.Lock()
	source := s.source
	s.mu.Unlock()
	if source != nil {
		return source, nil
	}
	handler := adapter.Get("wxchannels")
	if handler == nil {
		return nil, fmt.Errorf("视频号平台未初始化")
	}
	source, ok := handler.(wxchannels_account_batch_source)
	if !ok {
		return nil, fmt.Errorf("视频号平台不支持账号批量下载所需的接口")
	}
	return source, nil
}

func (s *WXChannelsAccountBatchService) task_manager() (wxchannels_account_batch_task_manager, error) {
	s.mu.Lock()
	tasks := s.tasks
	s.mu.Unlock()
	if tasks == nil {
		return nil, fmt.Errorf("下载任务服务未初始化")
	}
	return tasks, nil
}

// NormalizeWXChannelsAccountBatchAccounts parses a line-delimited account list,
// trimming whitespace, skipping blank lines and '#' comments, and removing
// duplicate entries while preserving order.
func NormalizeWXChannelsAccountBatchAccounts(text string, extra []string) []string {
	seen := make(map[string]struct{})
	accounts := make([]string, 0, len(extra)+8)
	add := func(raw string) {
		line := strings.TrimFunc(raw, func(r rune) bool {
			return r == '\ufeff' || unicode.IsSpace(r)
		})
		if line == "" || strings.HasPrefix(line, "#") {
			return
		}
		if _, exists := seen[line]; exists {
			return
		}
		seen[line] = struct{}{}
		accounts = append(accounts, line)
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		add(line)
	}
	for _, account := range extra {
		add(account)
	}
	return accounts
}

func normalize_account_batch_existing_action(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "skip":
		return "skip", nil
	case "duplicate", "overwrite", "error":
		return strings.ToLower(strings.TrimSpace(raw)), nil
	default:
		return "", fmt.Errorf("existing_action 必须是 skip、duplicate、overwrite 或 error")
	}
}

// Create validates the request, queues an asynchronous job and returns its
// initial snapshot. Only one active job is allowed at a time.
func (s *WXChannelsAccountBatchService) Create(request WXChannelsAccountBatchRequest) (*WXChannelsAccountBatchJob, error) {
	if s == nil {
		return nil, fmt.Errorf("批量下载服务未初始化")
	}
	accounts := NormalizeWXChannelsAccountBatchAccounts(request.Text, request.Accounts)
	if len(accounts) == 0 {
		return nil, fmt.Errorf("账号列表不能为空")
	}
	if request.MaxVideosPerAccount < 0 {
		return nil, fmt.Errorf("max_videos_per_account 不能小于 0")
	}
	action, err := normalize_account_batch_existing_action(request.ExistingAction)
	if err != nil {
		return nil, err
	}
	sequential := true
	if request.Sequential != nil {
		sequential = *request.Sequential
	}
	now := time.Now().UnixMilli()
	job_id := fmt.Sprintf("account_batch_%d_%d", now, s.sequence.Add(1))
	ctx, cancel := context.WithCancel(context.Background())

	account_states := make([]WXChannelsAccountBatchAccount, 0, len(accounts))
	for _, account := range accounts {
		account_states = append(account_states, WXChannelsAccountBatchAccount{
			Input:  account,
			Status: AccountBatchAccountStatusPending,
		})
	}
	job := &wxchannels_account_batch_job_state{
		id:                     job_id,
		status:                 AccountBatchJobStatusPending,
		sequential:             sequential,
		existing_action:        action,
		download_dir:           strings.TrimSpace(request.DownloadDir),
		max_videos_per_account: request.MaxVideosPerAccount,
		current_index:          -1,
		accounts:               account_states,
		created_at:             now,
		updated_at:             now,
		cancel:                 cancel,
	}

	s.mu.Lock()
	for _, existing := range s.jobs {
		if existing.status == AccountBatchJobStatusPending || existing.status == AccountBatchJobStatusRunning {
			s.mu.Unlock()
			cancel()
			return nil, fmt.Errorf("已有视频号账号批量下载任务正在运行，请等待完成或先取消")
		}
	}
	s.jobs[job_id] = job
	s.order = append(s.order, job_id)
	s.prune_locked()
	snapshot := clone_account_batch_job(job)
	s.mu.Unlock()

	go s.run(ctx, job_id)
	return snapshot, nil
}

func (s *WXChannelsAccountBatchService) prune_locked() {
	if s.retention <= 0 {
		s.retention = default_account_batch_retention_limit
	}
	if len(s.order) <= s.retention {
		return
	}
	kept := make([]string, 0, len(s.order))
	removable := len(s.order) - s.retention
	for _, id := range s.order {
		job := s.jobs[id]
		if removable > 0 && job != nil && !is_account_batch_job_active(job.status) {
			delete(s.jobs, id)
			removable--
			continue
		}
		kept = append(kept, id)
	}
	s.order = kept
}

func is_account_batch_job_active(status string) bool {
	return status == AccountBatchJobStatusPending || status == AccountBatchJobStatusRunning
}

func clone_account_batch_job(job *wxchannels_account_batch_job_state) *WXChannelsAccountBatchJob {
	if job == nil {
		return nil
	}
	accounts := make([]WXChannelsAccountBatchAccount, len(job.accounts))
	for i, account := range job.accounts {
		copied := account
		if len(account.TaskIDs) > 0 {
			copied.TaskIDs = append([]int(nil), account.TaskIDs...)
		}
		if len(account.Errors) > 0 {
			copied.Errors = append([]string(nil), account.Errors...)
		}
		accounts[i] = copied
	}
	return &WXChannelsAccountBatchJob{
		ID:                  job.id,
		Status:              job.status,
		Sequential:          job.sequential,
		ExistingAction:      job.existing_action,
		DownloadDir:         job.download_dir,
		MaxVideosPerAccount: job.max_videos_per_account,
		CurrentIndex:        job.current_index,
		Accounts:            accounts,
		Error:               job.error_message,
		CreatedAt:           job.created_at,
		UpdatedAt:           job.updated_at,
		StartedAt:           job.started_at,
		FinishedAt:          job.finished_at,
	}
}

// Get returns a snapshot of one job.
func (s *WXChannelsAccountBatchService) Get(job_id string) *WXChannelsAccountBatchJob {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.jobs[strings.TrimSpace(job_id)]
	if job == nil {
		return nil
	}
	return clone_account_batch_job(job)
}

// List returns job snapshots, newest first.
func (s *WXChannelsAccountBatchService) List() []*WXChannelsAccountBatchJob {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	jobs := make([]*wxchannels_account_batch_job_state, 0, len(s.jobs))
	for _, job := range s.jobs {
		jobs = append(jobs, job)
	}
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].created_at == jobs[j].created_at {
			return jobs[i].id > jobs[j].id
		}
		return jobs[i].created_at > jobs[j].created_at
	})
	result := make([]*WXChannelsAccountBatchJob, 0, len(jobs))
	for _, job := range jobs {
		result = append(result, clone_account_batch_job(job))
	}
	return result
}

// Cancel requests cancellation of a pending or running job. Existing download
// tasks created by the job are not deleted; only further account processing and
// account-level waiting stop.
func (s *WXChannelsAccountBatchService) Cancel(job_id string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	job := s.jobs[strings.TrimSpace(job_id)]
	if job == nil || !is_account_batch_job_active(job.status) {
		s.mu.Unlock()
		return false
	}
	cancel := job.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return true
}

// CancelAll stops all active jobs.
func (s *WXChannelsAccountBatchService) CancelAll() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.jobs))
	for _, job := range s.jobs {
		if is_account_batch_job_active(job.status) && job.cancel != nil {
			cancels = append(cancels, job.cancel)
		}
	}
	s.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func (s *WXChannelsAccountBatchService) run(ctx context.Context, job_id string) {
	defer func() {
		if recovered := recover(); recovered != nil {
			s.logger.Error().Interface("panic", recovered).Str("job_id", job_id).Msg("wxchannels account batch job panicked")
			s.finish_account_batch_job(job_id, AccountBatchJobStatusFailed, fmt.Sprintf("批量下载任务异常: %v", recovered))
		}
	}()

	now := time.Now().UnixMilli()
	s.mu.Lock()
	job := s.jobs[job_id]
	if job == nil {
		s.mu.Unlock()
		return
	}
	job.status = AccountBatchJobStatusRunning
	job.started_at = now
	job.updated_at = now
	account_count := len(job.accounts)
	s.mu.Unlock()

	completed_accounts := 0
	failed_accounts := 0
	cancelled := false
	for index := 0; index < account_count; index++ {
		if ctx.Err() != nil {
			cancelled = true
			s.mark_remaining_accounts_cancelled(job_id, index)
			break
		}
		s.mu.Lock()
		job := s.jobs[job_id]
		if job == nil {
			s.mu.Unlock()
			return
		}
		job.current_index = index
		job.updated_at = time.Now().UnixMilli()
		account := &job.accounts[index]
		account.Status = AccountBatchAccountStatusRunning
		account.Stage = AccountBatchStageResolving
		account.StartedAt = job.updated_at
		s.mu.Unlock()

		err := s.process_account(ctx, job_id, index)
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			cancelled = true
			s.mark_account_cancelled(job_id, index)
			s.mark_remaining_accounts_cancelled(job_id, index+1)
			break
		}
		s.mu.Lock()
		job = s.jobs[job_id]
		if job == nil {
			s.mu.Unlock()
			return
		}
		account = &job.accounts[index]
		account.FinishedAt = time.Now().UnixMilli()
		if err != nil {
			account.Status = AccountBatchAccountStatusFailed
			account.Error = err.Error()
			account.Stage = ""
			failed_accounts++
		} else {
			account.Status = AccountBatchAccountStatusCompleted
			account.Stage = ""
			completed_accounts++
		}
		job.updated_at = account.FinishedAt
		s.mu.Unlock()
	}
	if cancelled {
		s.finish_account_batch_job(job_id, AccountBatchJobStatusCancelled, "")
		return
	}
	status := AccountBatchJobStatusCompleted
	if failed_accounts > 0 && completed_accounts == 0 {
		status = AccountBatchJobStatusFailed
	}
	s.finish_account_batch_job(job_id, status, "")
}

func (s *WXChannelsAccountBatchService) finish_account_batch_job(job_id, status, message string) {
	now := time.Now().UnixMilli()
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.jobs[job_id]
	if job == nil {
		return
	}
	job.status = status
	job.finished_at = now
	job.updated_at = now
	if message != "" {
		job.error_message = message
	}
	if job.cancel != nil {
		job.cancel()
		job.cancel = nil
	}
}

func (s *WXChannelsAccountBatchService) mark_account_cancelled(job_id string, index int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.jobs[job_id]
	if job == nil || index < 0 || index >= len(job.accounts) {
		return
	}
	account := &job.accounts[index]
	account.Status = AccountBatchAccountStatusCancelled
	account.Stage = ""
	account.FinishedAt = time.Now().UnixMilli()
	job.updated_at = account.FinishedAt
}

func (s *WXChannelsAccountBatchService) mark_remaining_accounts_cancelled(job_id string, from int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.jobs[job_id]
	if job == nil {
		return
	}
	now := time.Now().UnixMilli()
	for index := from; index < len(job.accounts); index++ {
		account := &job.accounts[index]
		if account.Status != AccountBatchAccountStatusPending {
			continue
		}
		account.Status = AccountBatchAccountStatusCancelled
		account.FinishedAt = now
	}
	job.updated_at = now
}

func (s *WXChannelsAccountBatchService) update_account(job_id string, index int, update func(account *WXChannelsAccountBatchAccount)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.jobs[job_id]
	if job == nil || index < 0 || index >= len(job.accounts) {
		return
	}
	update(&job.accounts[index])
	job.updated_at = time.Now().UnixMilli()
}

func (s *WXChannelsAccountBatchService) account_options(job_id string) (sequential bool, download_dir string, existing_action string, max_videos int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.jobs[job_id]
	if job == nil {
		return false, "", "", 0, false
	}
	return job.sequential, job.download_dir, job.existing_action, job.max_videos_per_account, true
}

func (s *WXChannelsAccountBatchService) process_account(ctx context.Context, job_id string, index int) error {
	source, err := s.resolve_source()
	if err != nil {
		return err
	}
	tasks, err := s.task_manager()
	if err != nil {
		return err
	}
	sequential, download_dir, existing_action, max_videos, ok := s.account_options(job_id)
	if !ok {
		return fmt.Errorf("批量下载任务不存在")
	}

	var input string
	s.mu.Lock()
	if job := s.jobs[job_id]; job != nil && index >= 0 && index < len(job.accounts) {
		input = job.accounts[index].Input
	}
	s.mu.Unlock()
	if strings.TrimSpace(input) == "" {
		return fmt.Errorf("账号不能为空")
	}

	nickname, username, err := resolve_account_batch_contact(source, input)
	if err != nil {
		return err
	}
	s.update_account(job_id, index, func(account *WXChannelsAccountBatchAccount) {
		account.Nickname = nickname
		account.Username = username
		account.Stage = AccountBatchStageListing
	})

	if err := ctx.Err(); err != nil {
		return err
	}

	seen_objects := make(map[string]struct{})
	marker := ""
	page_count := 0
	created_task_ids := make([]int, 0)
	total := 0
	completed_processing := false

	for page_count < default_account_batch_max_pages {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw_page, err := source.FetchChannelsFeedListOfContact(username, marker)
		if err != nil {
			if page_count == 0 {
				return wrap_account_batch_source_error(err)
			}
			return fmt.Errorf("获取第 %d 页视频列表失败: %w", page_count+1, err)
		}
		page, err := parse_account_batch_feed_page(raw_page)
		if err != nil {
			return err
		}
		page_count++
		page_marker := strings.TrimSpace(page.Data.LastBuffer)
		for object_index, raw_object := range page.Data.Objects {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var probe wxchannels.ChannelsObject
			if err := json.Unmarshal(raw_object, &probe); err != nil {
				s.record_account_error(job_id, index, fmt.Sprintf("解析视频数据失败: %v", err), nil)
				continue
			}
			if probe.LiveInfo != nil || probe.ObjectDesc.MediaType == wxchannels.MediaTypeLive {
				continue
			}
			object_payload := raw_object
			contact := page.Data.Contact
			contact_patched := false
			if strings.TrimSpace(probe.Contact.Username) == "" && strings.TrimSpace(contact.Username) != "" {
				probe.Contact.Username = contact.Username
				contact_patched = true
			}
			if strings.TrimSpace(probe.Contact.Nickname) == "" && strings.TrimSpace(contact.Nickname) != "" {
				probe.Contact.Nickname = contact.Nickname
				contact_patched = true
			}
			if strings.TrimSpace(probe.Contact.HeadUrl) == "" && strings.TrimSpace(contact.HeadUrl) != "" {
				probe.Contact.HeadUrl = contact.HeadUrl
				contact_patched = true
			}
			if contact_patched {
				if payload, marshal_err := json.Marshal(&probe); marshal_err == nil {
					object_payload = payload
				}
			}
			object_key := strings.TrimSpace(probe.ID)
			if object_key == "" {
				object_key = fmt.Sprintf("page:%d:index:%d", page_count, object_index)
			}
			if _, exists := seen_objects[object_key]; exists {
				continue
			}
			if max_videos > 0 && total >= max_videos {
				completed_processing = true
				break
			}
			seen_objects[object_key] = struct{}{}
			total++
			s.update_account(job_id, index, func(account *WXChannelsAccountBatchAccount) {
				account.Total = total
			})

			task_ids, skipped, err := s.create_account_batch_task(tasks, object_payload, download_dir, existing_action)
			if err != nil {
				s.record_account_error(job_id, index, err.Error(), nil)
				continue
			}
			if skipped {
				s.update_account(job_id, index, func(account *WXChannelsAccountBatchAccount) {
					account.Skipped++
				})
				continue
			}
			created_task_ids = append(created_task_ids, task_ids...)
			s.update_account(job_id, index, func(account *WXChannelsAccountBatchAccount) {
				account.Created++
				account.TaskIDs = append(account.TaskIDs, task_ids...)
			})
		}
		if completed_processing {
			break
		}
		if page_marker == "" || page_marker == marker || len(page.Data.Objects) == 0 {
			break
		}
		marker = page_marker
		if page_count < default_account_batch_max_pages {
			if err := sleep_with_context(ctx, s.page_interval); err != nil {
				return err
			}
		}
	}

	if sequential && len(created_task_ids) > 0 {
		s.update_account(job_id, index, func(account *WXChannelsAccountBatchAccount) {
			account.Stage = AccountBatchStageDownloading
		})
		if err := s.wait_account_batch_tasks(ctx, job_id, index, tasks, created_task_ids); err != nil {
			return err
		}
	}
	return nil
}

func (s *WXChannelsAccountBatchService) create_account_batch_task(
	tasks wxchannels_account_batch_task_manager,
	raw_object json.RawMessage,
	download_dir string,
	existing_action string,
) ([]int, bool, error) {
	config := map[string]any{"platform": "wxchannels"}
	auto_start := true
	body := CreateDownloadTaskBody{
		Platform:    "wxchannels",
		Content:     raw_object,
		DownloadDir: download_dir,
		Config:      config,
		AutoStart:   &auto_start,
	}
	result, err := tasks.CreateTask(body)
	if err != nil {
		var duplicate *DuplicateTaskError
		if !errors.As(err, &duplicate) {
			return nil, false, err
		}
		switch existing_action {
		case "skip":
			return nil, true, nil
		case "duplicate", "overwrite":
			retry_config := map[string]any{
				"platform":  "wxchannels",
				"duplicate": existing_action == "duplicate",
				"overwrite": existing_action == "overwrite",
			}
			retry_body := body
			retry_body.Config = retry_config
			result, err = tasks.CreateTask(retry_body)
			if err != nil {
				return nil, false, err
			}
		default:
			return nil, false, fmt.Errorf("存在重复下载任务（任务 ID: %d）: %w", duplicate.ExistingTaskID, err)
		}
	}
	if result == nil || result.Task.Id <= 0 {
		return nil, false, fmt.Errorf("创建下载任务失败: 未返回任务 ID")
	}
	return []int{result.Task.Id}, false, nil
}

func (s *WXChannelsAccountBatchService) wait_account_batch_tasks(
	ctx context.Context,
	job_id string,
	index int,
	tasks wxchannels_account_batch_task_manager,
	task_ids []int,
) error {
	if len(task_ids) == 0 {
		return nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		statuses, err := tasks.TaskStatuses(task_ids)
		if err != nil {
			s.logger.Warn().Err(err).Str("job_id", job_id).Msg("failed to read batch download task statuses; continue next account")
			return nil
		}
		finished := 0
		failed := 0
		pending := 0
		for _, task_id := range task_ids {
			status, exists := statuses[task_id]
			if !exists {
				continue
			}
			switch status {
			case model.TaskStatusFinished:
				finished++
			case model.TaskStatusFailed, model.TaskStatusCancelled:
				failed++
			default:
				pending++
			}
		}
		s.update_account(job_id, index, func(account *WXChannelsAccountBatchAccount) {
			account.FinishedTasks = finished
			account.FailedTasks = failed
		})
		if pending == 0 {
			return nil
		}
		if err := sleep_with_context(ctx, s.wait_interval); err != nil {
			return err
		}
	}
}

func (s *WXChannelsAccountBatchService) record_account_error(job_id string, index int, message string, _ error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.jobs[job_id]
	if job == nil || index < 0 || index >= len(job.accounts) {
		return
	}
	account := &job.accounts[index]
	account.Failed++
	if len(account.Errors) < default_account_batch_max_errors {
		account.Errors = append(account.Errors, message)
	}
	job.updated_at = time.Now().UnixMilli()
}

type wxchannels_account_batch_feed_page struct {
	ErrCode int    `json:"errCode"`
	ErrMsg  string `json:"errMsg"`
	Data    struct {
		BaseResponse wxchannels.BaseResponse    `json:"BaseResponse"`
		Objects      []json.RawMessage          `json:"object"`
		Contact      wxchannels.ChannelsContact `json:"contact"`
		LastBuffer   string                     `json:"lastBuffer"`
	} `json:"data"`
}

func parse_account_batch_feed_page(raw json.RawMessage) (*wxchannels_account_batch_feed_page, error) {
	var page wxchannels_account_batch_feed_page
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, fmt.Errorf("解析视频号视频列表失败: %w", err)
	}
	if page.ErrCode != 0 {
		message := strings.TrimSpace(page.ErrMsg)
		if message == "" {
			message = fmt.Sprintf("视频号返回错误码 %d", page.ErrCode)
		}
		return nil, errors.New(message)
	}
	if page.Data.BaseResponse.Ret != 0 {
		message := strings.TrimSpace(page.Data.BaseResponse.ErrMsg.String)
		if message == "" {
			message = fmt.Sprintf("视频号返回错误码 %d", page.Data.BaseResponse.Ret)
		}
		return nil, errors.New(message)
	}
	return &page, nil
}

func resolve_account_batch_contact(source wxchannels_account_batch_source, input string) (nickname string, username string, err error) {
	trimmed := strings.TrimSpace(input)
	if strings.HasSuffix(trimmed, "@finder") {
		return strings.TrimSuffix(trimmed, "@finder"), trimmed, nil
	}
	raw, err := source.SearchChannelsContact(trimmed, "")
	if err != nil {
		return "", "", wrap_account_batch_source_error(err)
	}
	var response wxchannels.ChannelsContactSearchResp
	if err := json.Unmarshal(raw, &response); err != nil {
		return "", "", fmt.Errorf("解析视频号账号搜索结果失败: %w", err)
	}
	if response.ErrCode != 0 {
		message := strings.TrimSpace(response.ErrMsg)
		if message == "" {
			message = fmt.Sprintf("视频号返回错误码 %d", response.ErrCode)
		}
		return "", "", errors.New(message)
	}
	if response.Data.BaseResponse.Ret != 0 {
		message := strings.TrimSpace(response.Data.BaseResponse.ErrMsg.String)
		if message == "" {
			message = fmt.Sprintf("视频号返回错误码 %d", response.Data.BaseResponse.Ret)
		}
		return "", "", errors.New(message)
	}
	exact_matches := make([]wxchannels.ChannelsContact, 0, 1)
	seen_usernames := make(map[string]struct{})
	candidates := make([]string, 0, 5)
	for _, item := range response.Data.InfoList {
		contact := item.Contact
		username := strings.TrimSpace(contact.Username)
		if username == "" {
			continue
		}
		if len(candidates) < 5 {
			candidates = append(candidates, value_or_placeholder(contact.Nickname, username))
		}
		if strings.TrimSpace(contact.Nickname) == trimmed {
			if _, exists := seen_usernames[username]; exists {
				continue
			}
			seen_usernames[username] = struct{}{}
			exact_matches = append(exact_matches, contact)
		}
	}
	if len(exact_matches) == 0 {
		message := fmt.Sprintf("未找到昵称完全匹配的视频号账号: %s", trimmed)
		if len(candidates) > 0 {
			message += "；候选账号: " + strings.Join(candidates, "、")
		}
		return "", "", errors.New(message)
	}
	if len(exact_matches) > 1 {
		names := make([]string, 0, len(exact_matches))
		for _, contact := range exact_matches {
			names = append(names, contact.Username)
		}
		return "", "", fmt.Errorf("存在多个同名视频号账号，请改用 username（@finder 后缀）: %s", strings.Join(names, "、"))
	}
	contact := exact_matches[0]
	return strings.TrimSpace(contact.Nickname), strings.TrimSpace(contact.Username), nil
}

func value_or_placeholder(value, placeholder string) string {
	if strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return placeholder
}

func wrap_account_batch_source_error(err error) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	if strings.Contains(message, "initialize the client socket connection") || strings.Contains(message, "no client is available") {
		return fmt.Errorf("视频号页面未连接，请先在微信中打开视频号页面: %w", err)
	}
	return err
}

func sleep_with_context(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// TaskStatuses returns current status values for the requested task IDs.
func (s *DownloadTaskService) TaskStatuses(task_ids []int) (map[int]int, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("应用未初始化，数据库不可用")
	}
	statuses := make(map[int]int, len(task_ids))
	unique_ids := make([]int, 0, len(task_ids))
	seen := make(map[int]struct{}, len(task_ids))
	for _, task_id := range task_ids {
		if task_id <= 0 {
			continue
		}
		if _, exists := seen[task_id]; exists {
			continue
		}
		seen[task_id] = struct{}{}
		unique_ids = append(unique_ids, task_id)
	}
	for start := 0; start < len(unique_ids); start += download_task_status_batch_size {
		end := start + download_task_status_batch_size
		if end > len(unique_ids) {
			end = len(unique_ids)
		}
		type task_status_row struct {
			Id     int
			Status int
		}
		var rows []task_status_row
		if err := s.db.Model(&model.DownloadTask{}).
			Select("id, status").
			Where("id IN ?", unique_ids[start:end]).
			Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			statuses[row.Id] = row.Status
		}
	}
	return statuses, nil
}
