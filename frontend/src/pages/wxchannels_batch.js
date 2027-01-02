import { Alert, AlertDescription, AlertTitle, Button, Checkbox, FilePicker, Input, Select, Textarea } from "../dmui.js";
import { WXChannelsBatchViewModel } from "./wxchannels_batch.model.js";

function account_display_name(account) {
  return account.nickname || account.input || account.username || "未命名账号";
}

function account_status_class(status) {
  return `wx-batch-account-status wx-batch-account-status-${status || "pending"}`;
}

function account_stats_text(account) {
  const parts = [];
  if (account.total > 0) parts.push(`视频 ${account.total}`);
  if (account.created > 0) parts.push(`新建 ${account.created}`);
  if (account.skipped > 0) parts.push(`跳过 ${account.skipped}`);
  if (account.failed > 0) parts.push(`失败 ${account.failed}`);
  if (account.created > 0 && (account.finished_tasks > 0 || account.failed_tasks > 0)) {
    parts.push(`下载完成 ${account.finished_tasks}${account.failed_tasks > 0 ? ` / 失败 ${account.failed_tasks}` : ""}`);
  }
  return parts.join(" · ");
}

function WXChannelsBatchForm(props) {
  const vm$ = props.store;
  return View({ class: "wx-batch-form" }, [
    View({ class: "wx-batch-field" }, [
      View({ class: "wx-batch-label" }, ["视频号账号列表"]),
      Textarea({
        store: vm$.ui.input_accounts$,
        class: "dm-textarea--tall",
        attributes: {
          n: "wx-batch-accounts-input",
          rows: "10",
          spellcheck: "false",
          "aria-label": "视频号账号列表，每行一个账号",
        },
      }),
      View({ class: "wx-batch-hint" }, [
        "每行一个视频号昵称（完全匹配），也支持直接填写以 @finder 结尾的 username；# 开头的行会被忽略。",
      ]),
    ]),
    View({ class: "wx-batch-file-row" }, [
      View({ class: "wx-batch-label" }, ["从文本文件导入"]),
      FilePicker({
        store: vm$.ui.input_accounts_file$,
        name: "wx-batch-accounts-file",
        class: "wx-batch-file-picker",
        accept: ".txt,text/plain",
        title: "选择账号文本文件",
        hint: "或把 .txt 文件拖到这里",
        inputLabel: "选择账号文本文件",
        onChange(event) {
          vm$.methods.handleFileChange(event);
        },
      }),
    ]),
    View({ class: "wx-batch-field" }, [
      View({ class: "wx-batch-label" }, ["下载目录（可选）"]),
      Input({
        store: vm$.ui.input_download_dir$,
        attributes: {
          n: "wx-batch-download-dir-input",
          type: "text",
          autocomplete: "off",
          "aria-label": "下载目录",
        },
      }),
    ]),
    View({ class: "wx-batch-field wx-batch-existing-action" }, [
      View({ class: "wx-batch-label" }, ["已存在相同任务或文件时"]),
      Select({
        store: vm$.ui.select_existing_action$,
        class: "wx-batch-existing-action-select",
        attributes: {
          n: "wx-batch-existing-action-select",
          "aria-label": "已存在相同任务或文件时的处理方式",
        },
      }),
    ]),
    View({ class: "wx-batch-options" }, [
      Checkbox({
        store: vm$.ui.checkbox_sequential$,
        id: "wxBatchSequential",
        text: "每个账号的视频下载完成后再处理下一个账号",
        textAttributes: { n: "wx-batch-sequential-text" },
        attributes: {
          n: "wx-batch-sequential-checkbox",
          "aria-label": "每个账号下载完成后再处理下一个账号",
        },
      }),
    ]),
    View({ class: "wx-batch-actions" }, [
      Button(
        {
          store: vm$.ui.btn_submit$,
          class: "dm-button--toolbar",
          attributes: { n: "wx-batch-submit-action", type: "button" },
          prefix: Timeless.Icon({ name: "download", size: 16 }),
        },
        ["开始批量下载"],
      ),
      Button(
        {
          store: vm$.ui.btn_cancel$,
          class: "dm-button--toolbar",
          attributes: { n: "wx-batch-cancel-action", type: "button" },
          prefix: Timeless.Icon({ name: "circle-x", size: 16 }),
        },
        ["取消当前任务"],
      ),
      Button(
        {
          store: vm$.ui.btn_refresh$,
          class: "dm-button--toolbar",
          attributes: { n: "wx-batch-refresh-action", type: "button" },
          prefix: Timeless.Icon({ name: "refresh-cw", size: 16 }),
        },
        ["刷新任务状态"],
      ),
    ]),
  ]);
}

function WXChannelsBatchJobAccounts(props) {
  const vm$ = props.store;
  return View({ class: "wx-batch-account-list", attributes: { n: "wx-batch-account-list" } }, [
    For({
      each: vm$.state.accounts,
      key: "input",
      render(account_) {
        const account = account_ && account_.value !== undefined ? account_.value : account_;
        const stats = account_stats_text(account);
        const stage = vm$.methods.accountStageLabel(account.stage);
        return View(
          {
            class: "wx-batch-account-row",
            attributes: { n: "wx-batch-account-row" },
          },
          [
            View({ class: "wx-batch-account-main" }, [
              View({ class: "wx-batch-account-name" }, [account_display_name(account)]),
              account.username
                ? View({ class: "wx-batch-account-username" }, [account.username])
                : null,
            ].filter(Boolean)),
            View({ class: "wx-batch-account-meta" }, [
              View(
                {
                  class: account_status_class(account.status),
                  attributes: { n: "wx-batch-account-status" },
                },
                [vm$.methods.accountStatusLabel(account.status)],
              ),
              stage
                ? View({ class: "wx-batch-account-stage" }, [stage])
                : null,
              stats
                ? View({ class: "wx-batch-account-stats" }, [stats])
                : null,
            ].filter(Boolean)),
            account.error
              ? View({ class: "wx-batch-account-error" }, [account.error])
              : null,
            account.errors && account.errors.length > 0
              ? View({ class: "wx-batch-account-error" }, [
                  account.errors.slice(0, 3).join("；"),
                ])
              : null,
          ].filter(Boolean),
        );
      },
    }),
  ]);
}

function WXChannelsBatchJobPanel(props) {
  const vm$ = props.store;
  return View({ class: "wx-batch-job dm-panel", attributes: { n: "wx-batch-job-panel" } }, [
    View({ class: "wx-batch-job-header" }, [
      View({ class: "wx-batch-job-title" }, ["批量下载任务"]),
      View({ class: "wx-batch-job-id" }, [vm$.state.job_id]),
    ]),
    View({ class: "wx-batch-job-summary-row" }, [
      View({ class: "wx-batch-job-status" }, [vm$.state.job_status_text]),
    ]),
    View({ class: "wx-batch-job-summary" }, [vm$.state.summary]),
    Show({
      when: vm$.state.job_error,
      ok() {
        return View({ class: "wx-batch-error", attributes: { n: "wx-batch-job-error" } }, [
          vm$.state.job_error,
        ]);
      },
    }),
    WXChannelsBatchJobAccounts({ store: vm$ }),
  ]);
}

export default function WXChannelsBatchPageView(props) {
  const vm$ = WXChannelsBatchViewModel(props);
  return View(
    {
      class: "content-page wx-batch-page page",
      attributes: { n: "wx-batch-page" },
      onMounted() {
        vm$.methods.ready();
      },
      onUnmounted() {
        vm$.methods.destroy();
      },
    },
    [
      View({ class: "content-main wx-batch-main" }, [
        View({ class: "wx-batch-panel dm-panel" }, [
          View({ class: "wx-batch-heading" }, [
            View({ class: "wx-batch-title" }, ["视频号多账号批量下载"]),
            View({ class: "wx-batch-description" }, [
              "在一个文本里写下多个视频号账号，按顺序搜索账号、获取作品列表并创建下载任务。请先在微信中打开任意视频号页面。",
            ]),
          ]),
          WXChannelsBatchForm({ store: vm$ }),
          Show({
            when: vm$.state.error,
            ok() {
              return Alert(
                {
                  variant: "destructive",
                  class: "wx-batch-alert",
                  attributes: { n: "wx-batch-error-alert", "aria-live": "assertive" },
                },
                [
                  AlertTitle({}, ["操作失败"]),
                  AlertDescription(
                    { attributes: { n: "wx-batch-error-message" } },
                    [vm$.state.error],
                  ),
                ],
              );
            },
          }),
        ]),
        Show({
          when: vm$.state.has_job,
          ok() {
            return WXChannelsBatchJobPanel({ store: vm$ });
          },
        }),
      ]),
    ],
  );
}
