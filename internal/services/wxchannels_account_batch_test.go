package services

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"wx_channel/internal/database/model"
)

type fake_account_batch_source struct {
	mu       sync.Mutex
	search   map[string]string   // keyword -> raw response
	feeds    map[string][]string // username -> raw page responses in order
	queries  []string
	fetchErr error
}

func (f *fake_account_batch_source) SearchChannelsContact(keyword string, next_marker string) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, "search:"+keyword)
	raw, ok := f.search[keyword]
	if !ok {
		return json.RawMessage(`{"errCode":0,"data":{"BaseResponse":{"Ret":0},"infoList":[]}}`), nil
	}
	return json.RawMessage(raw), nil
}

func (f *fake_account_batch_source) FetchChannelsFeedListOfContact(username string, next_marker string) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, "feed:"+username+":"+next_marker)
	pages := f.feeds[username]
	if len(pages) == 0 {
		return json.RawMessage(`{"errCode":0,"data":{"BaseResponse":{"Ret":0},"object":[],"lastBuffer":""}}`), nil
	}
	if next_marker == "" {
		return json.RawMessage(pages[0]), nil
	}
	for i := 1; i < len(pages); i++ {
		return json.RawMessage(pages[i]), nil
	}
	return json.RawMessage(`{"errCode":0,"data":{"BaseResponse":{"Ret":0},"object":[],"lastBuffer":""}}`), nil
}

type fake_account_batch_tasks struct {
	mu            sync.Mutex
	nextID        int
	created       []CreateDownloadTaskBody
	events        []string
	statusFn      func(ids []int) map[int]int
	duplicateNext bool
	onCreate      func(body CreateDownloadTaskBody, id int)
}

func (f *fake_account_batch_tasks) CreateTask(body CreateDownloadTaskBody) (*CreateTaskResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.duplicateNext {
		f.duplicateNext = false
		return nil, &DuplicateTaskError{ExistingTaskID: 7, ExistingTaskName: "dup", IncomingUniqueID: "dup"}
	}
	f.nextID++
	id := f.nextID
	f.created = append(f.created, body)
	f.events = append(f.events, fmt.Sprintf("create:%d", id))
	if f.onCreate != nil {
		f.onCreate(body, id)
	}
	return &CreateTaskResult{Task: model.DownloadTask{Id: id}}, nil
}

func (f *fake_account_batch_tasks) TaskStatuses(task_ids []int) (map[int]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, fmt.Sprintf("status:%v", task_ids))
	if f.statusFn != nil {
		return f.statusFn(task_ids), nil
	}
	statuses := make(map[int]int, len(task_ids))
	for _, id := range task_ids {
		statuses[id] = model.TaskStatusFinished
	}
	return statuses, nil
}

func newTestAccountBatchService(source *fake_account_batch_source, tasks *fake_account_batch_tasks) *WXChannelsAccountBatchService {
	service := NewWXChannelsAccountBatchService(nil)
	service.source = source
	service.tasks = tasks
	service.page_interval = time.Millisecond
	service.wait_interval = time.Millisecond
	return service
}

func waitForAccountBatchJob(t *testing.T, service *WXChannelsAccountBatchService, id string) *WXChannelsAccountBatchJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job := service.Get(id)
		if job != nil && !is_account_batch_job_active(job.Status) {
			return job
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("job %s did not finish in time: %+v", id, service.Get(id))
	return nil
}

func TestNormalizeWXChannelsAccountBatchAccounts(t *testing.T) {
	accounts := NormalizeWXChannelsAccountBatchAccounts("\ufeff账号A\r\n\n # 注释\n账号B\n账号A\n账号C", []string{" 账号B ", "", "账号D"})
	want := []string{"账号A", "账号B", "账号C", "账号D"}
	if len(accounts) != len(want) {
		t.Fatalf("got %v, want %v", accounts, want)
	}
	for i := range want {
		if accounts[i] != want[i] {
			t.Fatalf("got %v, want %v", accounts, want)
		}
	}
}

func TestWXChannelsAccountBatchSequentialDownload(t *testing.T) {
	source := &fake_account_batch_source{
		search: map[string]string{
			"账号A": `{"errCode":0,"data":{"BaseResponse":{"Ret":0},"infoList":[{"contact":{"username":"a@finder","nickname":"账号A"}}]}}`,
			"账号B": `{"errCode":0,"data":{"BaseResponse":{"Ret":0},"infoList":[{"contact":{"username":"b@finder","nickname":"账号B"}}]}}`,
		},
		feeds: map[string][]string{
			"a@finder": {
				`{"errCode":0,"data":{"BaseResponse":{"Ret":0},"object":[{"id":"v1"},{"id":"v2"},{"id":"live1","liveInfo":{"liveId":"x"}}],"lastBuffer":"p2"}}`,
				`{"errCode":0,"data":{"BaseResponse":{"Ret":0},"object":[{"id":"v3"}],"lastBuffer":""}}`,
			},
			"b@finder": {
				`{"errCode":0,"data":{"BaseResponse":{"Ret":0},"object":[{"id":"v4"}],"lastBuffer":""}}`,
			},
		},
	}
	tasks := &fake_account_batch_tasks{}
	service := newTestAccountBatchService(source, tasks)
	sequential := true
	job, err := service.Create(WXChannelsAccountBatchRequest{Text: "账号A\n账号B", Sequential: &sequential})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	finished := waitForAccountBatchJob(t, service, job.ID)
	if finished.Status != AccountBatchJobStatusCompleted {
		t.Fatalf("job status = %s, error = %s", finished.Status, finished.Error)
	}
	if finished.CurrentIndex != 1 {
		t.Fatalf("current_index = %d, want 1", finished.CurrentIndex)
	}
	if len(finished.Accounts) != 2 {
		t.Fatalf("accounts = %d, want 2", len(finished.Accounts))
	}
	a := finished.Accounts[0]
	if a.Status != AccountBatchAccountStatusCompleted || a.Nickname != "账号A" || a.Username != "a@finder" || a.Total != 3 || a.Created != 3 || a.FinishedTasks != 3 {
		t.Fatalf("account A snapshot = %+v", a)
	}
	b := finished.Accounts[1]
	if b.Status != AccountBatchAccountStatusCompleted || b.Total != 1 || b.Created != 1 || b.FinishedTasks != 1 {
		t.Fatalf("account B snapshot = %+v", b)
	}
	if len(tasks.created) != 4 {
		t.Fatalf("created tasks = %d, want 4", len(tasks.created))
	}
	// Sequential job should wait for account A tasks before creating account B tasks.
	status_index := -1
	for i, event := range tasks.events {
		if event == "status:[1 2 3]" {
			status_index = i
		}
		if event == "create:4" && status_index < 0 {
			t.Fatalf("account B task created before account A finished: %v", tasks.events)
		}
	}
	if status_index < 0 {
		t.Fatalf("account A status was not checked: %v", tasks.events)
	}
}

func TestWXChannelsAccountBatchNonSequentialDoesNotWait(t *testing.T) {
	source := &fake_account_batch_source{
		search: map[string]string{
			"账号A": `{"errCode":0,"data":{"BaseResponse":{"Ret":0},"infoList":[{"contact":{"username":"a@finder","nickname":"账号A"}}]}}`,
		},
		feeds: map[string][]string{
			"a@finder": {`{"errCode":0,"data":{"BaseResponse":{"Ret":0},"object":[{"id":"v1"}],"lastBuffer":""}}`},
		},
	}
	statuses_checked := false
	tasks := &fake_account_batch_tasks{statusFn: func(ids []int) map[int]int {
		statuses_checked = true
		return map[int]int{ids[0]: model.TaskStatusDownloading}
	}}
	service := newTestAccountBatchService(source, tasks)
	sequential := false
	job, err := service.Create(WXChannelsAccountBatchRequest{Text: "账号A", Sequential: &sequential})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	finished := waitForAccountBatchJob(t, service, job.ID)
	if finished.Status != AccountBatchJobStatusCompleted {
		t.Fatalf("job status = %s", finished.Status)
	}
	if statuses_checked {
		t.Fatalf("non-sequential job should not wait for task statuses")
	}
}

func TestWXChannelsAccountBatchMissingExactNickname(t *testing.T) {
	source := &fake_account_batch_source{
		search: map[string]string{
			"账号A": `{"errCode":0,"data":{"BaseResponse":{"Ret":0},"infoList":[{"contact":{"username":"other@finder","nickname":"账号A官方"}}]}}`,
		},
	}
	tasks := &fake_account_batch_tasks{}
	service := newTestAccountBatchService(source, tasks)
	job, err := service.Create(WXChannelsAccountBatchRequest{Text: "账号A"})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	finished := waitForAccountBatchJob(t, service, job.ID)
	if finished.Status != AccountBatchJobStatusFailed {
		t.Fatalf("job status = %s, want failed", finished.Status)
	}
	if len(finished.Accounts) != 1 || finished.Accounts[0].Status != AccountBatchAccountStatusFailed {
		t.Fatalf("accounts = %+v", finished.Accounts)
	}
	if !strings.Contains(finished.Accounts[0].Error, "未找到昵称完全匹配") {
		t.Fatalf("error = %q", finished.Accounts[0].Error)
	}
	if len(tasks.created) != 0 {
		t.Fatalf("created tasks = %d, want 0", len(tasks.created))
	}
}

func TestWXChannelsAccountBatchSkipsDuplicateTask(t *testing.T) {
	source := &fake_account_batch_source{
		search: map[string]string{
			"账号A": `{"errCode":0,"data":{"BaseResponse":{"Ret":0},"infoList":[{"contact":{"username":"a@finder","nickname":"账号A"}}]}}`,
		},
		feeds: map[string][]string{
			"a@finder": {`{"errCode":0,"data":{"BaseResponse":{"Ret":0},"object":[{"id":"v1"},{"id":"v2"}],"lastBuffer":""}}`},
		},
	}
	tasks := &fake_account_batch_tasks{duplicateNext: true}
	service := newTestAccountBatchService(source, tasks)
	job, err := service.Create(WXChannelsAccountBatchRequest{Text: "账号A", ExistingAction: "skip"})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	finished := waitForAccountBatchJob(t, service, job.ID)
	if finished.Status != AccountBatchJobStatusCompleted {
		t.Fatalf("job status = %s", finished.Status)
	}
	account := finished.Accounts[0]
	if account.Skipped != 1 || account.Created != 1 || account.Total != 2 {
		t.Fatalf("account = %+v", account)
	}
}

func TestWXChannelsAccountBatchCancelWaiting(t *testing.T) {
	source := &fake_account_batch_source{
		search: map[string]string{
			"账号A": `{"errCode":0,"data":{"BaseResponse":{"Ret":0},"infoList":[{"contact":{"username":"a@finder","nickname":"账号A"}}]}}`,
			"账号B": `{"errCode":0,"data":{"BaseResponse":{"Ret":0},"infoList":[{"contact":{"username":"b@finder","nickname":"账号B"}}]}}`,
		},
		feeds: map[string][]string{
			"a@finder": {`{"errCode":0,"data":{"BaseResponse":{"Ret":0},"object":[{"id":"v1"}],"lastBuffer":""}}`},
			"b@finder": {`{"errCode":0,"data":{"BaseResponse":{"Ret":0},"object":[{"id":"v2"}],"lastBuffer":""}}`},
		},
	}
	tasks := &fake_account_batch_tasks{statusFn: func(ids []int) map[int]int {
		statuses := make(map[int]int, len(ids))
		for _, id := range ids {
			statuses[id] = model.TaskStatusDownloading
		}
		return statuses
	}}
	service := newTestAccountBatchService(source, tasks)
	service.wait_interval = 5 * time.Millisecond
	sequential := true
	job, err := service.Create(WXChannelsAccountBatchRequest{Text: "账号A\n账号B", Sequential: &sequential})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(tasks.created) == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if len(tasks.created) == 0 {
		t.Fatalf("task was not created before cancel")
	}
	if !service.Cancel(job.ID) {
		t.Fatalf("cancel returned false")
	}
	finished := waitForAccountBatchJob(t, service, job.ID)
	if finished.Status != AccountBatchJobStatusCancelled {
		t.Fatalf("job status = %s, want cancelled", finished.Status)
	}
	if finished.Accounts[0].Status != AccountBatchAccountStatusCancelled {
		t.Fatalf("account A status = %s", finished.Accounts[0].Status)
	}
	if finished.Accounts[1].Status != AccountBatchAccountStatusCancelled {
		t.Fatalf("account B status = %s", finished.Accounts[1].Status)
	}
	if len(tasks.created) != 1 {
		t.Fatalf("created tasks after cancel = %d, want 1", len(tasks.created))
	}
}
