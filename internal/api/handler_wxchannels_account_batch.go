package api

import (
	"strings"

	"github.com/gin-gonic/gin"

	result "wx_channel/internal/apiresult"
	"wx_channel/internal/services"
)

type wxchannels_account_batch_create_body struct {
	Accounts            []string `json:"accounts"`
	Text                string   `json:"text"`
	DownloadDir         string   `json:"download_dir"`
	ExistingAction      string   `json:"existing_action"`
	Sequential          *bool    `json:"sequential"`
	MaxVideosPerAccount int      `json:"max_videos_per_account"`
}

// handle_wxchannels_account_batch_create creates a multi-account batch download job.
// POST /api/v1/wxchannels/account_batch/jobs
func (c *APIClient) handle_wxchannels_account_batch_create(ctx *gin.Context) {
	var body wxchannels_account_batch_create_body
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, "不合法的请求参数: "+err.Error())
		return
	}
	if c.wxchannels_account_batch_service == nil {
		result.Err(ctx, 500, "视频号账号批量下载服务未初始化")
		return
	}
	job, err := c.wxchannels_account_batch_service.Create(services.WXChannelsAccountBatchRequest{
		Accounts:            body.Accounts,
		Text:                body.Text,
		DownloadDir:         body.DownloadDir,
		ExistingAction:      body.ExistingAction,
		Sequential:          body.Sequential,
		MaxVideosPerAccount: body.MaxVideosPerAccount,
	})
	if err != nil {
		result.Err(ctx, 400, err.Error())
		return
	}
	result.Ok(ctx, job)
}

// handle_wxchannels_account_batch_list lists retained batch download jobs.
// GET /api/v1/wxchannels/account_batch/jobs
func (c *APIClient) handle_wxchannels_account_batch_list(ctx *gin.Context) {
	if c.wxchannels_account_batch_service == nil {
		result.Err(ctx, 500, "视频号账号批量下载服务未初始化")
		return
	}
	result.Ok(ctx, gin.H{"jobs": c.wxchannels_account_batch_service.List()})
}

// handle_wxchannels_account_batch_get returns one batch download job.
// GET /api/v1/wxchannels/account_batch/jobs/:id
func (c *APIClient) handle_wxchannels_account_batch_get(ctx *gin.Context) {
	if c.wxchannels_account_batch_service == nil {
		result.Err(ctx, 500, "视频号账号批量下载服务未初始化")
		return
	}
	job_id := strings.TrimSpace(ctx.Param("id"))
	job := c.wxchannels_account_batch_service.Get(job_id)
	if job == nil {
		result.Err(ctx, 404, "批量下载任务不存在")
		return
	}
	result.Ok(ctx, job)
}

// handle_wxchannels_account_batch_cancel cancels a running batch download job.
// POST /api/v1/wxchannels/account_batch/jobs/:id/cancel
func (c *APIClient) handle_wxchannels_account_batch_cancel(ctx *gin.Context) {
	if c.wxchannels_account_batch_service == nil {
		result.Err(ctx, 500, "视频号账号批量下载服务未初始化")
		return
	}
	job_id := strings.TrimSpace(ctx.Param("id"))
	if !c.wxchannels_account_batch_service.Cancel(job_id) {
		result.Err(ctx, 400, "批量下载任务不存在或已结束")
		return
	}
	result.Ok(ctx, gin.H{"id": job_id, "cancelled": true})
}
