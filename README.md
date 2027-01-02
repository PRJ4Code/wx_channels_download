# 微信视频号下载助手（wechat-channels-download-helper）

开源、轻量、开箱即用的微信视频号视频下载工具，支持 Windows、macOS 和 Linux。无需复杂配置，启动后自动安装证书、配置代理并注入下载按钮，在视频号页面即可一键下载视频。

## 核心特点

- **开箱即用**：单文件可执行程序，首次运行自动安装根证书并启动代理服务
- **页面内一键下载**：在视频号首页推荐、视频详情页注入下载按钮，按钮未注入时提供悬浮兜底按钮
- **作者作品批量下载**：在作者详情页一键获取该作者全部视频并创建下载任务，支持任务队列与中断创建
- **多账号批量下载**：在文本文件或管理页面中填写多个视频号账号（昵称或 `@finder` username），按顺序自动搜索账号、获取作品列表并创建下载任务
- **清晰度可选**：默认下载当前播放清晰度，也可在下载菜单中选择其他画质
- **下载管理**：提供可视化下载列表，支持下载记录、筛选、暂停/恢复、批量删除以及已存在任务或文件跳过/覆盖/重复下载策略
- **可视化管理页面**：访问 `http://127.0.0.1:2022` 管理下载任务、账号批量、并发数、证书等配置
- **可扩展**：提供本地 API、MCP 服务、命令行工具及下载钩子，方便自动化与二次开发

> **适用微信版本**：当前已在 **微信 PC 端 4.2.2.14** 版本上验证可用（Windows）。如果升级微信后出现下载按钮不显示或下载失败，通常是微信页面结构或解密方式发生变化，请关注后续更新。

## 下载安装

前往 [Releases](https://github.com/PRJ4Code/wechat-channels-download-helper/releases) 下载对应平台的构建包：

| 平台 | 文件后缀 |
| --- | --- |
| Windows x86_64 | `windows_x86_64` |
| macOS Apple Silicon | `darwin_arm64` |
| macOS Intel | `darwin_x86_64` |
| Linux x86_64 | `linux_x86_64` |
| Linux arm64 | `linux_arm64` |

> Windows 平台带有 `safe` 标记的包未使用 UPX 压缩，体积稍大，但更不容易被杀毒软件误报。

### Windows

解压后直接双击运行 `wechat-channels-download-helper.exe`（首次运行会弹出 UAC 管理员授权窗口，请选择「是」）。也可以直接下载单文件 `.exe` 运行，无需额外配置。

首次打开会自动安装根证书并设置系统代理，终端提示「代理服务启动成功」后即可使用。

### macOS

```sh
chmod +x ./wechat-channels-download-helper
sudo ./wechat-channels-download-helper
```

如果系统提示「文件不能打开」，请到「系统设置 → 隐私与安全性」中允许来自未签名开发者的应用。完成首次授权后，后续可直接双击运行。详细说明见 [macOS 运行文档](./docs/guide/start.md#macos)。

### Linux

```sh
chmod +x ./wechat-channels-download-helper
sudo ./wechat-channels-download-helper
```

根据系统发行版安装根证书，步骤见 [手动安装根证书](./docs/guide/certificate.md)。

## 使用步骤

打开微信 PC 端，点击需要下载的视频，视频下方的操作栏会多出一个下载按钮：

![视频下载按钮](./docs/assets/screenshot1.png)

如果页面改版导致按钮未能插入，页面侧边或底部会出现悬浮下载按钮，功能相同：

| 首页推荐 | 视频详情页 |
| --- | --- |
| ![首页推荐](docs/assets/fixed_btn1.jpg) | ![视频详情页](docs/assets/fixed_btn2.jpg) |

等待视频开始播放后暂停，点击下载按钮即可下载视频。下载成功后会在上方显示已下载的文件，文件名末尾会标示该视频质量：

![视频下载成功](./docs/assets/screenshot2.png)

下载按钮默认下载当前播放的视频质量，可在下拉菜单中选择其他清晰度。

## 设置下载路径

视频号视频和图文作品会自动按账号昵称创建子目录管理，最终保存结构类似：

```text
下载目录/
  人民日报/
    标题_清晰度.mp4
  央视新闻/
    标题_清晰度.mp4
```

可以通过下面任意一种方式设置下载目录：

**方式一：管理页面（推荐）**

打开管理页面 `http://127.0.0.1:2022`，点击左下角「设置 → 下载」，修改「下载目录」中的路径，点击「保存并重启」即可生效。下载并发数（最大并发任务数、资源并发数、分段并发数、连接并发数）也在这个页面设置。

**方式二：批量下载时单独指定**

在管理页面「账号批量」的「下载目录（可选）」中填写本次任务的下载目录；留空则使用全局下载目录。命令行批量下载可使用 `--download-dir` 参数：

```sh
wechat-channels-download-helper batch --file accounts.txt --download-dir "D:/视频号下载"
```

**方式三：修改配置文件**

在可执行文件同目录的 `config.yaml` 中修改 `download.dir`（支持 `%UserDownloads%`、`%CWD%` 变量，也可以填写绝对路径）：

```yaml
download:
  dir: "D:/视频号下载"
```

修改配置文件后需要重启应用生效。

## 批量下载

在作者详情页会插入「批量下载」按钮，点击后会获取该作者的所有视频并创建下载任务。任务不会同时全部开始，而是按队列每次执行 3 个任务，其余任务保持 `wait` 状态依次执行。

| 批量下载按钮 | 下载列表 |
| --- | --- |
| ![批量下载按钮](./docs/assets/batch_downloading1.png) | ![下载列表](./docs/assets/batch_downloading2.png) |

批量下载过程中支持中断任务创建；下载记录可在下载列表面板查看，并支持筛选、暂停/开始全部及批量删除。

### 多账号批量下载

在一个文本文件中每行写一个视频号账号，即可按顺序批量下载多个账号的视频。程序会对每个账号依次执行：搜索账号 → 获取作品列表 → 创建下载任务。

**使用管理页面：**

1. 启动下载器，并在微信 PC 端打开任意视频号页面。
2. 打开管理页面 `http://127.0.0.1:2022`，进入左侧「账号批量」页面。
3. 在文本框中每行填写一个账号，或点击「从文本文件导入」选择 `.txt` 文件；可选设置本次任务的下载目录（留空使用设置中的下载目录，每个账号会自动在目录下创建同名子目录）、已存在相同任务或文件时的处理方式（默认「跳过已存在」），以及是否每个账号下载完成后再处理下一个。
4. 点击「开始批量下载」，页面会显示每个账号的进度。

| 填写账号列表 | 查看批量任务进度 |
| --- | --- |
| ![填写账号列表](./docs/assets/wxchannels_multi_accounts1.png) | ![查看批量任务进度](./docs/assets/wxchannels_multi_accounts2.png) |

**账号文本格式：**

```text
# 以 # 开头的是注释行，空行会被忽略
人民日报
央视新闻
sph123@finder
```

- 每行一个账号，支持视频号完整昵称（需要与搜索结果中的昵称完全一致），也支持以 `@finder` 结尾的 username。
- 不确定 username 时直接填写完整昵称即可，任务列表会自动显示解析出的 username。
- 遇到同名账号时会提示候选 username，改用 username 即可。
- 重复账号自动去重，已存在的相同任务默认跳过，中断后可直接重新运行。

**使用命令行：**

```sh
wechat-channels-download-helper batch --file accounts.txt
```

可选参数 `--download-dir`、`--max-videos`、`--sequential`、`--no-wait` 等，详见[多账号批量下载文档](./docs/feature/wxchannels/batch.md#按文本批量下载多个账号)。

## 常见问题

- [没有下载按钮 / 按钮注入失败](./docs/faq/button_inject_failed.md)
- [网络无法访问 / 与 Clash 等代理软件共用](./docs/faq/network_failed.md)
- [手动安装根证书](./docs/guide/certificate.md)
- [Windows PowerShell 问题](./docs/faq/powershell.md)
- [Windows 服务超时](./docs/faq/windows_service_timeout.md)

## 更多文档

- [配置说明](./docs/config/)
- [批量下载作者所有视频](./docs/feature/wxchannels/batch.md)
- [下载文件名模板](./docs/feature/filename.md)
- [下载钩子](./docs/feature/download-hooks.md)
- [本地 API](./docs/feature/api.md)
- [MCP 服务](./docs/feature/mcp.md)
- [命令行用法](./docs/cli/)
- [Docker 使用](./docs/guide/docker.md)
- [完整文档](https://github.com/PRJ4Code/wechat-channels-download-helper/tree/main/docs/)

## 鸣谢

本项目基于 [ltaoo/wx_channels_download](https://github.com/ltaoo/wx_channels_download) 二次开发，感谢原作者及所有贡献者。

前端解密部分参考自 https://github.com/kanadeblisst00/WechatVideoSniffer2.0 ，后端解密代码来自 https://github.com/Hanson/WechatSphDecrypt 。

## ⚠️ 免责声明

```text
本项目为开源项目
仅用于技术交流学习和研究的目的
请遵守法律法规,请勿用作任何非法用途
否则造成一切后果自负
若您下载并使用即视为您知晓并同意
```
