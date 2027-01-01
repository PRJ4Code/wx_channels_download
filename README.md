# 微信视频号下载器

体积小、使用简单，支持 Windows 和 macOS 的微信视频号视频下载工具。启动后自动配置代理并注入下载按钮，在视频号页面即可一键下载视频。

本项目基于 [ltaoo/wx_channels_download](https://github.com/ltaoo/wx_channels_download) 二次开发，并修复了批量下载功能。

> **适用微信版本**：当前已在 **微信 PC 端 4.2.2.14** 版本上验证可用（Windows）。如果升级微信后出现下载按钮不显示或下载失败，通常是微信页面结构或解密方式发生变化，请关注后续更新。

## 

> **适用微信版本**：当前已在 **微信 PC 端 4.2.2.14** 版本上验证可用（Windows）。如果升级微信后出现下载按钮不显示或下载失败，通常是微信页面结构或解密方式发生变化，请关注后续更新。

## 功能特性

- **开箱即用**：单文件可执行程序，首次运行自动安装根证书并启动代理服务
- **页面内下载**：在微信视频号页面注入下载按钮，支持首页推荐、视频详情页及悬浮兜底按钮
- **批量下载**：在作者详情页一键获取该作者的全部视频并批量创建下载任务，支持任务队列与中断创建
- **多清晰度选择**：默认下载当前播放清晰度，也可在菜单中切换其他质量
- **下载记录**：下载完成后在页面顶部显示已下载文件
- **跨平台**：支持 Windows x86_64、macOS（Intel / Apple Silicon）和 Linux
- **可扩展**：提供本地 API、MCP 服务、命令行工具及下载钩子，方便二次开发与自动化
- **可视化配置**：启动后可访问管理页面 `http://127.0.0.1:2022`

## 下载安装

前往 [Releases](https://github.com/ltaoo/wx_channels_download/releases) 下载对应平台的构建包：

| 平台 | 文件后缀 |
| --- | --- |
| Windows x86_64 | `windows_x86_64` |
| macOS Apple Silicon | `darwin_arm64` |
| macOS Intel | `darwin_x86_64` |
| Linux x86_64 | `linux_x86_64` |
| Linux arm64 | `linux_arm64` |

> Windows 平台带有 `safe` 标记的包未使用 UPX 压缩，体积稍大，但更不容易被杀毒软件误报。

### Windows

下载 `windows_x86_64` 压缩包并解压，直接双击运行 `wx_video_download.exe` 即可（首次运行会弹出 UAC 管理员授权窗口，请选择「是」）。

也可以直接下载单文件 `.exe` 运行，无需额外配置。

首次打开会自动安装根证书并设置系统代理，终端提示「代理服务启动成功」后即可使用。已安装证书会跳过安装证书步骤。

### macOS

1. 赋予执行权限：

```sh
chmod +x ./wx_video_download
```

2. 首次运行需要使用管理员权限：

```sh
sudo ./wx_video_download
```

3. 若系统提示「文件不能打开」，请到「系统设置 → 隐私与安全性」中允许来自未签名开发者的应用，再次运行时选择 `Open Anyway`。

完成首次授权后，后续可直接双击 `wx_video_download` 运行。详细说明见 [macOS 运行文档](./docs/guide/start.md#macos)。

### Linux

```sh
chmod +x ./wx_video_download
sudo ./wx_video_download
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

## 批量下载

在作者详情页会插入「批量下载」按钮，点击后会获取该作者的所有视频并创建下载任务。任务不会同时全部开始，而是按队列每次执行 3 个任务，其余任务保持 `wait` 状态依次执行。

| 批量下载按钮 | 下载列表 |
| --- | --- |
| ![批量下载按钮](./docs/assets/batch_downloading1.png) | ![下载列表](./docs/assets/batch_downloading2.png) |

批量下载过程中支持中断任务创建；下载记录可在下载列表面板查看，并支持筛选、暂停/开始全部及批量删除。

## 常见问题

- [没有下载按钮 / 按钮注入失败](./docs/faq/button_inject_failed.md)
- [网络无法访问 / 与 Clash 等代理软件共用](./docs/faq/network_failed.md)
- [手动安装根证书](./docs/guide/certificate.md)
- [Windows PowerShell 问题](./docs/faq/powershell.md)
- [Windows 服务超时](./docs/faq/windows_service_timeout.md)

## 配置与进阶

默认配置可直接使用，如需修改端口、下载目录、文件名模板或代理模式，可在可执行文件同目录创建 `config.yaml`（模板见 [`internal/config/config.template.yaml`](./internal/config/config.template.yaml)）。

- [配置说明](./docs/config/)
- [下载文件名模板](./docs/feature/filename.md)
- [批量下载作者所有视频](./docs/feature/wxchannels/batch.md)
- [下载钩子](./docs/feature/download-hooks.md)
- [长视频处理](./docs/feature/long-video.md)
- [本地 API](./docs/feature/api.md)
- [MCP 服务](./docs/feature/mcp.md)
- [命令行用法](./docs/cli/)
- [Docker 使用](./docs/guide/docker.md)
- [完整文档](https://ltaoo.github.io/wx_channels_download/)

## 从源码构建

需要 Go 1.24+ 环境。

### Windows

```bat
build\build.bat windows --zip
```

### macOS / Linux

```sh
bash build/build.sh windows --zip
bash build/build.sh macos --zip
bash build/build.sh linux --zip
```

输出文件位于当前目录（或通过 `OUTPUT_DIR` 指定）。Windows 构建如需内嵌图标与版本信息，可先执行：

```sh
go run github.com/tc-hib/go-winres@latest make --in ./build/winres.json --arch amd64
```

开发调试时，以管理员身份启动终端后运行：

```sh
go run main.go
```

## 鸣谢

本项目基于 [ltaoo/wx_channels_download](https://github.com/ltaoo/wx_channels_download) 二次开发，感谢原作者及所有贡献者。

前端解密部分参考自
<br>
https://github.com/kanadeblisst00/WechatVideoSniffer2.0
<br>

后端解密代码来自
<br>
https://github.com/Hanson/WechatSphDecrypt

## ⚠️ 免责声明

```text
本项目为开源项目
仅用于技术交流学习和研究的目的
请遵守法律法规,请勿用作任何非法用途
否则造成一切后果自负
若您下载并使用即视为您知晓并同意
```
