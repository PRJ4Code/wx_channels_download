function option(label, value) {
  return new Timeless.vm.SelectItemCore({ label, value });
}

function normalize_job(raw) {
  const source = raw && typeof raw === "object" ? raw : {};
  const accounts = Array.isArray(source.accounts)
    ? source.accounts.map((account) => {
        const item = account && typeof account === "object" ? account : {};
        return {
          input: String(item.input || ""),
          nickname: String(item.nickname || ""),
          username: String(item.username || ""),
          status: String(item.status || "pending"),
          stage: String(item.stage || ""),
          error: String(item.error || ""),
          total: Number(item.total) || 0,
          created: Number(item.created) || 0,
          skipped: Number(item.skipped) || 0,
          failed: Number(item.failed) || 0,
          task_ids: Array.isArray(item.task_ids) ? item.task_ids : [],
          finished_tasks: Number(item.finished_tasks) || 0,
          failed_tasks: Number(item.failed_tasks) || 0,
          errors: Array.isArray(item.errors) ? item.errors : [],
        };
      })
    : [];
  return {
    id: String(source.id || ""),
    status: String(source.status || "pending"),
    sequential: source.sequential !== false,
    existing_action: String(source.existing_action || "skip"),
    download_dir: String(source.download_dir || ""),
    current_index: Number(source.current_index ?? -1),
    accounts,
    error: String(source.error || ""),
  };
}

function job_is_active(status) {
  return status === "pending" || status === "running";
}

function account_status_label(status) {
  const labels = {
    pending: "等待中",
    running: "进行中",
    completed: "已完成",
    failed: "失败",
    cancelled: "已取消",
  };
  return labels[status] || status || "未知";
}

function account_stage_label(stage) {
  const labels = {
    resolving: "搜索账号",
    listing: "获取视频列表",
    downloading: "等待下载完成",
  };
  return labels[stage] || "";
}

function job_status_label(status) {
  const labels = {
    pending: "排队中",
    running: "运行中",
    completed: "已完成",
    failed: "失败",
    cancelled: "已取消",
  };
  return labels[status] || status || "未知";
}

export function WXChannelsBatchViewModel(props) {
  const client = props && props.client;
  const accounts_text_ = ref("");
  const download_dir_ = ref("");
  const sequential_ = ref(true);
  const existing_action_ = ref("skip");
  const job_ = ref(null);
  const submitting_ = ref(false);
  const cancelling_ = ref(false);
  const refreshing_ = ref(false);
  const error_ = ref("");
  let poll_timer = 0;
  let poll_sequence = 0;
  let disposed = false;

  const has_job_ = computed(job_, (job) => Boolean(job && job.id));
  const active_ = computed(job_, (job) => Boolean(job && job_is_active(job.status)));
  const job_id_ = computed(job_, (job) => (job && job.id) || "");
  const job_status_text_ = computed(job_, (job) => {
    if (!job) return "";
    const label = job_status_label(job.status);
    if (job.accounts.length > 0 && job.current_index >= 0 && job_is_active(job.status)) {
      return `${label} · 第 ${Math.min(job.current_index + 1, job.accounts.length)} / ${job.accounts.length} 个账号`;
    }
    return label;
  });
  const accounts_ = computed(job_, (job) => (job && job.accounts) || []);
  const summary_ = computed(job_, (job) => {
    if (!job) return "";
    let completed = 0;
    let failed = 0;
    let cancelled = 0;
    let created = 0;
    let skipped = 0;
    job.accounts.forEach((account) => {
      if (account.status === "completed") completed += 1;
      if (account.status === "failed") failed += 1;
      if (account.status === "cancelled") cancelled += 1;
      created += account.created || 0;
      skipped += account.skipped || 0;
    });
    return `账号：完成 ${completed} / 失败 ${failed} / 取消 ${cancelled}，新建任务 ${created}，跳过 ${skipped}`;
  });
  const job_error_text_ = computed(job_, (job) => (job && job.error) || "");

  const reqs = {
    create: new Timeless.kit.RequestCore(
      (body) => window.request.post("/api/v1/wxchannels/account_batch/jobs", body),
      { client },
    ),
    list: new Timeless.kit.RequestCore(
      () => window.request.get("/api/v1/wxchannels/account_batch/jobs"),
      { client },
    ),
    get: new Timeless.kit.RequestCore(
      (id) => window.request.get(`/api/v1/wxchannels/account_batch/jobs/${encodeURIComponent(id)}`),
      { client },
    ),
    cancel: new Timeless.kit.RequestCore(
      (id) => window.request.post(`/api/v1/wxchannels/account_batch/jobs/${encodeURIComponent(id)}/cancel`),
      { client },
    ),
  };

  const ui = {
    input_accounts$: new Timeless.vm.InputCore({
      defaultValue: "",
      placeholder: "每行写一个视频号账号昵称，例如：\n人民日报\n央视新闻\n或 username（以 @finder 结尾）",
      allowClear: false,
      onChange(value) {
        accounts_text_.as(String(value || ""));
      },
    }),
    input_accounts_file$: new Timeless.vm.FilePickerCore({
      accept: ".txt,text/plain",
      multiple: false,
    }),
    input_download_dir$: new Timeless.vm.InputCore({
      defaultValue: "",
      placeholder: "留空使用设置中的下载目录；每个账号会自动创建同名子目录",
      allowClear: true,
      onChange(value) {
        download_dir_.as(String(value || ""));
      },
    }),
    checkbox_sequential$: new Timeless.vm.CheckboxCore({
      checked: true,
      onChange(checked) {
        sequential_.as(Boolean(checked));
      },
    }),
    select_existing_action$: new Timeless.vm.SelectCore({
      defaultValue: "skip",
      position: "item-aligned",
      options: [
        option("跳过已存在（默认）", "skip"),
        option("覆盖已存在", "overwrite"),
        option("重复下载", "duplicate"),
        option("遇到已存在时报错", "error"),
      ],
      onChange(value) {
        existing_action_.as(value || "skip");
      },
    }),
    btn_submit$: new Timeless.vm.ButtonCore({
      variant: "primary",
      onClick() {
        return submit();
      },
    }),
    btn_cancel$: new Timeless.vm.ButtonCore({
      variant: "outline",
      disabled: true,
      onClick() {
        return cancel_current();
      },
    }),
    btn_refresh$: new Timeless.vm.ButtonCore({
      variant: "outline",
      onClick() {
        return refresh_current();
      },
    }),
  };

  const unlistens = [
    submitting_.subscribe({
      onChange(value) {
        if (value) ui.btn_submit$.setLoading(true);
        else ui.btn_submit$.setLoading(false);
      },
    }),
    cancelling_.subscribe({
      onChange(value) {
        if (value) ui.btn_cancel$.setLoading(true);
        else ui.btn_cancel$.setLoading(false);
      },
    }),
    refreshing_.subscribe({
      onChange(value) {
        if (value) ui.btn_refresh$.setLoading(true);
        else ui.btn_refresh$.setLoading(false);
      },
    }),
    active_.subscribe({
      onChange(value) {
        if (value) {
          ui.btn_cancel$.enable();
          ui.btn_submit$.disable();
        } else {
          ui.btn_cancel$.disable();
          ui.btn_submit$.enable();
        }
      },
    }),
  ];

  function stop_poll() {
    poll_sequence += 1;
    if (poll_timer) {
      window.clearTimeout(poll_timer);
      poll_timer = 0;
    }
  }

  function schedule_poll(delay = 1500) {
    if (disposed) return;
    if (poll_timer) window.clearTimeout(poll_timer);
    const sequence = poll_sequence;
    poll_timer = window.setTimeout(() => {
      poll_timer = 0;
      if (disposed || sequence !== poll_sequence) return;
      poll_job(sequence);
    }, delay);
  }

  function apply_job(raw) {
    const job = raw && raw.id ? normalize_job(raw) : null;
    job_.as(job);
    if (job && job.error) error_.as(job.error);
    return job;
  }

  async function poll_job(sequence) {
    const current = job_.value;
    if (!current || !current.id || disposed) return;
    const result = await reqs.get.run(current.id);
    if (disposed || sequence !== poll_sequence) return;
    if (result.error) {
      error_.as(result.error.message || String(result.error));
      schedule_poll(3000);
      return;
    }
    const job = apply_job(result.data);
    if (job && job_is_active(job.status)) {
      schedule_poll();
    }
  }

  async function load_latest() {
    if (disposed) return null;
    const result = await reqs.list.run();
    if (disposed) return result;
    if (result.error) {
      error_.as(result.error.message || String(result.error));
      return result;
    }
    const jobs = (result.data && result.data.jobs) || [];
    if (jobs.length > 0) {
      const job = apply_job(jobs[0]);
      if (job && job_is_active(job.status)) {
        stop_poll();
        schedule_poll();
      }
    }
    return result;
  }

  async function refresh_current() {
    if (refreshing_.value || submitting_.value) return null;
    refreshing_.as(true);
    error_.as("");
    try {
      if (job_.value && job_.value.id) {
        const result = await reqs.get.run(job_.value.id);
        if (result.error) {
          error_.as(result.error.message || String(result.error));
          return result;
        }
        const job = apply_job(result.data);
        if (job && job_is_active(job.status)) {
          stop_poll();
          schedule_poll();
        }
        return result;
      }
      return await load_latest();
    } finally {
      refreshing_.as(false);
    }
  }

  async function submit() {
    if (submitting_.value || disposed) return null;
    error_.as("");
    const text = String(accounts_text_.value || "").trim();
    if (!text) {
      error_.as("请先填写或导入视频号账号列表");
      return null;
    }
    const body = {
      text,
      download_dir: String(download_dir_.value || "").trim(),
      sequential: Boolean(sequential_.value),
      existing_action: String(existing_action_.value || "skip"),
    };
    submitting_.as(true);
    try {
      const result = await reqs.create.run(body);
      if (disposed) return result;
      if (result.error) {
        error_.as(result.error.message || String(result.error));
        return result;
      }
      stop_poll();
      const job = apply_job(result.data);
      if (job && job_is_active(job.status)) schedule_poll(400);
      return result;
    } finally {
      submitting_.as(false);
    }
  }

  async function cancel_current() {
    const current = job_.value;
    if (cancelling_.value || !current || !current.id) return null;
    cancelling_.as(true);
    error_.as("");
    try {
      const result = await reqs.cancel.run(current.id);
      if (disposed) return result;
      if (result.error) {
        error_.as(result.error.message || String(result.error));
        return result;
      }
      stop_poll();
      schedule_poll(200);
      return result;
    } finally {
      cancelling_.as(false);
    }
  }

  function set_accounts_text(text) {
    const value = String(text || "");
    accounts_text_.as(value);
    if (ui.input_accounts$.value !== value) {
      ui.input_accounts$.setValue(value, { silence: true });
    }
  }

  function handle_file_change(event) {
    const target = event && event.target;
    const element = target && typeof target.get$elm === "function" ? target.get$elm() : target;
    const files = element && element.files ? Array.from(element.files) : [];
    if (element && "value" in element) element.value = "";
    if (files.length === 0) return false;
    import_files(files);
    return true;
  }

  function import_files(files) {
    const list = Array.from(files || []);
    const file = list[0];
    if (!file) return;
    const finish = (text) => {
      set_accounts_text(text);
      error_.as("");
    };
    const fail = (err) => {
      error_.as(`读取文件失败：${(err && err.message) || err}`);
    };
    if (typeof file.text === "function") {
      file.text().then(finish).catch(fail);
      return;
    }
    const reader = new FileReader();
    reader.onload = () => finish(String(reader.result || ""));
    reader.onerror = () => fail(reader.error);
    reader.readAsText(file);
  }

  function ready() {
    return load_latest();
  }

  function destroy() {
    if (disposed) return;
    disposed = true;
    stop_poll();
    unlistens.forEach((unlisten) => {
      if (typeof unlisten === "function") unlisten();
    });
    Object.values(reqs).forEach((request) => {
      if (request && typeof request.destroy === "function") request.destroy();
    });
    Object.values(ui).forEach((store) => {
      if (store && typeof store.destroy === "function") store.destroy();
    });
  }

  return {
    state: {
      accounts: accounts_,
      accounts_text: accounts_text_,
      active: active_,
      error: error_,
      has_job: has_job_,
      job_error: job_error_text_,
      job_id: job_id_,
      job_status_text: job_status_text_,
      summary: summary_,
    },
    ui,
    methods: {
      accountStatusLabel: account_status_label,
      accountStageLabel: account_stage_label,
      cancelCurrent: cancel_current,
      destroy,
      handleFileChange: handle_file_change,
      ready,
      refreshCurrent: refresh_current,
      submit,
    },
  };
}
