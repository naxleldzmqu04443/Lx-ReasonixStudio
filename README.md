<p align="center">
  <img src="docs/logo-ghost-wave-effect.svg" alt="Reasonix Studio" width="360"/>
</p>

<h3 align="center">Reasonix Studio</h3>
<p align="center">一个可以长期放着跑的本地编码代理 · Lx 维护分支</p>

<p align="center">
  <a href="./README.en.md">English</a>
  &nbsp;·&nbsp;
  <strong>简体中文</strong>
</p>

<p align="center">
  <a href="./LICENSE"><img src="https://img.shields.io/badge/license-MIT-8b949e.svg?style=flat-square&labelColor=161b22" alt="license"/></a>
  <img src="https://img.shields.io/badge/based%20on-studio--v2.4.0-58a6ff.svg?style=flat-square&labelColor=161b22" alt="based on studio-v2.4.0"/>
</p>

<br/>

> [!NOTE]
> 上游 [esengine/DeepSeek-Reasonix](https://github.com/esengine/DeepSeek-Reasonix) 已经停止维护。这里不是它的续作，只是一个人用顺手了的版本。

## 关于这个分支

本项目基于 [esengine/DeepSeek-Reasonix](https://github.com/esengine/DeepSeek-Reasonix) 的 `studio-v2.4.0` 改进而来。

基本上一直是自己在用，很久没有跟进官方的新功能。用 Reasonix 半年了，从最早的 Reasonix 版本一路用到 Reasonix Studio，后来就一直停在 Studio 上。最近看到官方停止维护，心里挺感慨的 —— 于是把这份一直在用的版本整理出来。

## 这个版本改了什么

在 `studio-v2.4.0` 的基础上：

| 功能 | 做了什么 |
| --- | --- |
| **图片** | 可以发送图片，AI 也能主动用 `view_image` 检查本地图片；模型支持时还会把图片显示出来 |
| **内置浏览器** | 参考官方最新基线集成，用软件自带的固定版本 Chromium，让 AI 打开、读取、操作和调试网页 |
| **会话导出** | 一键把整段会话导出成 Markdown，保存位置自己选 |
| **内置提示词** | 提供一版优化过的内置提示词，随时可以切回原始版本 |
| **会话压缩** | 压缩阈值和压缩思考强度都能自己调，避免上下文过长导致费用暴涨 |
| **内置定时器** | AI 可以在会话里创建、查看、停止提醒 |

### 用起来要注意的

- **压缩阈值**是触发压缩的上下文占用比例，范围 `0.10–0.90`，默认 `0.28`。调低会更早压缩、更省钱，但保留的上下文也更少。
- **压缩思考强度**只作用于压缩过程，日常回答仍用你原本设置的思考强度。
- **内置提示词**和**发送时间**这两个开关，**中途切换会让当前会话的前缀缓存失效** —— 想改就新开一个会话再改。
- **内置浏览器**关掉后，浏览器工具不会发给模型；它用的是软件自带的 Chromium，不碰你的系统浏览器。
- **允许无效 HTTPS 证书**只对新建的隔离浏览器会话生效，默认仍然校验证书。
- **内置定时器**关掉只是暂停创建和触发，已有的定时器会保留。

这些开关都在 **设置 → 自定义**。没有大刀阔斧的改动，但足够满足我日常使用。如果它不合你的用法，换别的软件完全没问题 —— 发出来只是给喜欢和需要它的人。

## 为什么不基于官方最终版

因为我对 Reasonix 最糟糕的体验，恰恰来自它频繁的更新迭代，而且常常不太顾及稳定性：更新后经常冒出一堆问题（有些功能感觉还没实际用满两天就发出来了）。有时候上一版用得好好的功能，下一版直接删掉或改版，而新引入的功能我又经常用不到。

所以早在 `2.4.0` 附近，我就把代码拉下来自行维护了，一路改到现在。为了保持稳定，**这个版本不会基于官方最新代码重新移植**，只会挑我觉得实用的功能移植过来。

代价也很直接：比较实用的 SSH 目前还不支持。如果确实需要，我会考虑用另一种方式实现远端访问。

## 安装

只提供桌面版（Reasonix Studio），两种获取方式。

### 方式一：下载安装包

到 [Releases](https://github.com/naxleldzmqu04443/ReasonixStudio-Lx/releases) 下载对应平台的包：

| 平台 | 包 | 架构 |
| --- | --- | --- |
| Windows | `.exe` 安装器 | x64 |
| Linux | `.deb` / `.AppImage` | x64 |
| macOS | `.dmg` / `.zip` | Apple Silicon / Intel |

> 安装包**没有签名**。Windows 首次运行会出现 SmartScreen 提示，点「更多信息 → 仍要运行」；macOS 需要右键 → 打开，或到「系统设置 → 隐私与安全性」里允许。

### 方式二：自己编译

需要 **Go 1.25+**、**Node 20+**、**pnpm 10**。

```sh
git clone https://github.com/naxleldzmqu04443/ReasonixStudio-Lx.git
cd ReasonixStudio-Lx

# 前端
pnpm --dir desktop/frontend-next install
pnpm --dir desktop/frontend-next build

# 编译 Go 后端（把 win-x64 换成目标平台：win-x64 / linux-x64 / mac-arm64 / mac-x64）
mkdir -p desktop/electron/bin/win-x64
(cd desktop && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags desktop -ldflags "-s -w" \
  -o electron/bin/win-x64/reasonix-electron-host.exe ./electron-host)

# 打包
pnpm --dir desktop/electron install
pnpm --dir desktop/electron dist:win     # 或 dist:linux / dist:mac
```

产物在 `desktop/electron/dist/`。

## 快速开始

1. 安装并启动 Reasonix Studio
2. 在应用里配置 Provider 和模型
3. 开始对话

常用开关都在 **设置 → 自定义**：图片输入、AI 主动显示图片、内置浏览器、内置定时器、任务完成通知、压缩阈值、思考强度等。

## 文档

上游文档大部分仍然适用：

- [使用指南](./docs/GUIDE.md)
- [CLI 参考](./docs/CLI.md)
- [配置路径](./docs/CONFIG_PATHS.md)
- [检查点与回滚](./docs/CHECKPOINTS.md)
- [扩展开发](./docs/EXTENSIONS.md)

## 致谢

- 上游项目 [esengine/DeepSeek-Reasonix](https://github.com/esengine/DeepSeek-Reasonix) 及其全体贡献者

## License

MIT — 见 [LICENSE](./LICENSE)