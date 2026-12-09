# ClipRec · 录屏剪辑工具

## 正式发布与同步（2026-12-09）

本轮提速功能 `52dbab0` 已替换正式版、快进合并 `main` 并推送 GitHub，远端提交已核对一致；后续发布记录提交不改变运行包。正式主程序已启动，后台预热就绪；安装、源码运行及构建目录的 EXE SHA256 均为 `07FCAE56…452FD9`，不带隔离标志。原配置及 71 份录像保留，便携 ZIP 的 26 个文件已核验，输出仍为 `dist/release/ClipRec-Windows-x64.zip`，SHA256 `CBB4A7BD…89C51C`。运行包留本地，GitHub 同步源码、测试和项目记录；仓库现名为 [ClipRec-video-editing-tool](https://github.com/cjs-linlin/ClipRec-video-editing-tool)，既有 origin 保持不变。

部署、回滚备份及验证边界见 [停止与复制提速](docs/停止与复制提速.md) 和 [正式发布记录](tests/停止与复制提速正式发布.json)。异机首帧、实际复制粘贴及无 F2 编辑的稳定提速仍待验证。下方“未替换/未提交”均为前一轮验收交付沿革。

## 当前维护：停止与复制提速（2026-12-08）

用户要求排查 Windows 10/11 首次停止后进入剪辑慢及复制慢，并明确复制通常发生在剪段、变速、裁剪或 F2 后。当前独立 `perf/stop-copy-latency` 分支的本轮实现、独立复审、离线/增量和包核验均通过，待异机实际验收；未提交、合并或推送。最终包路径、启动方式、改动和验证见 [停止与复制提速](docs/停止与复制提速.md)。

本轮含一次性剪辑运行时预热、停止合音元数据复用、严格原样副本快通道和 F2 动态滤镜线程优化。无 F2 编辑后的稳定提速尚未确认；本机隐藏组件/CLI 不代表 Windows10/11 异机首帧或粘贴验收。新验收包独立放在用户 Temp，配置和数据隔离；正式安装版及 `src/app/ClipRec.exe` 仍为原已验收版本，直接启动它们不能验证本轮修改。

## 当前验收版（2026-12-03）

用户已确认当前正式版及停止后进入剪辑的连续加载反馈正常，授权打包、合并及上传GitHub。当前包含系统声音与麦克风录制支持、剪辑音量增益（预览/保存/复制一致）、F2默认2倍/250ms、按钮内联导出反馈，以及停止交接提速与连续加载动效；保留点击反馈、拖拽标注、暂停/继续、取消、图标与首播兼容修正。

免安装运行包固定输出到 `dist/release/ClipRec/`，已解压，可直接运行 `ClipRec.exe`；同目录外提供 `dist/release/ClipRec-Windows-x64.zip` 和 `SHA256SUMS.txt`。运行包含已验收的FFmpeg依赖，不含个人录像、设置和测试缓存。当前默认导出路径需要可用D盘，完整说明见包内README。

重新打包（使用现有已构建运行文件，不修改正式进程）：

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\src\app\Package-Portable.ps1
```

源码备份仓库：https://github.com/cjs-linlin/ClipRec 。运行包、Go工具链、媒体EXE和缓存均被Git忽略。以下版本说明保留为历史记录。

## 本地版本管理（2026-12-01）

项目根为唯一 Git 仓库边界。已验收 G1 于 2026-12-01 按用户授权从 `feat/g1-recording-tools` 快进合并至本地 `main`，功能提交为 `e8c0bb3e6596d1c8dcdd43c686445f72f471e7d4`；原功能分支保留，不配置远程或 push。G1 正式运行包、人工验收与替换记录见 [G1验证记录](tests/G1验证记录.md)。

仓库维护代码、设计资源、文档和测试证据；本机 Go、FFmpeg/ffprobe、编译 EXE/DLL、构建目录及测试缓存由 `.gitignore` 排除。其他机器检出后需另行准备这些运行/构建依赖。

G2（R09—R13）已获用户 v3 人工验收，并按当前代码完成正式包替换；当前代码包含单列离线验证的时间轴流畅度修正。正式入口为 `C:\Users\陈俊森\AppData\Local\Programs\ClipRec\ClipRec.exe`，证据与哈希见 [G2验证记录](tests/G2验证记录.md) 和 [发布清单](tests/G2正式包发布记录.json)。本地版本按 G2 分支提交并快进合入 main，不 push。

## 项目简介

ClipRec 是面向 Windows 10/11 用户的本地录屏与剪辑工具，提供区域选择、音频输入、原生视频预览、分割裁剪、撤销重做、剪贴板复制与 MP4 导出。现有 Go 主程序、PowerShell/WPF 编辑器和 FFmpeg 媒体处理工程保持原有布局。

## 当前阶段

已有项目在标准工作区持续维护。G1 录制工具与 G2 编辑器 UI/设置已实施并完成人工验收，正式包已更新；当前进度与验证边界见 `docs/项目状态.md`。

G3/R18真实录屏整包已获用户全部人工验收：平滑剪辑进度、精简轨道、点击/双击、F2实时放大与恢复、标注及剪辑导出均正常，无二次放大。已按授权完成本地提交/合并及正式发布，正式进程路径与文件哈希核对通过；正式入口继续使用上述安装目录，证据见 [G3验收记录](tests/G3验收与发布记录.md) 和 [发布清单](tests/G3正式包发布记录.json)。不push、不开启新需求。

G4录制视觉与标注已获用户人工验收，已按授权合并main并完成正式发布，进程路径与哈希核验通过。后续功能微调和视觉优化，离线回归通过后直接自动关闭旧实例、更新并重启正式版，不再要求手动切换测试入口；规则见AGENTS.md，发布记录保留回滚信息。
G4补充（强波纹、拖拽箭头、F2标注、暂停/继续、取消）已完成离线审测试，已按用户授权合并并自动正式发布，旧进程已退出、正式版已重启并核验路径/哈希，临时预览入口已移除。

## 使用说明

运行环境为 Windows 10 22H2 / Windows 11 x64、Windows PowerShell 5.1、WPF 与系统媒体解码能力。

- 正常启动：双击 `src/app/Start-ClipRec.cmd`。当前工程已保留 `ClipRec.exe`、互操作 DLL，以及 `tools/ffmpeg.exe` 和 `tools/ffprobe.exe`，无需为本次迁移下载依赖。
- 演示预览：双击 `src/app/Preview-Native.cmd`，使用项目自带 `assets/demo.mp4`。
- 原启动脚本报错提示中的 `README.txt`，现对应 [原使用说明](docs/history/README.txt)。
- 当前运行工程根为 `src/app/`，Go 包与原有测试位于 `src/app/src/`。旧技术文档使用的“项目根目录”均应理解为这个运行工程根。
- 录制与设置仍保存在用户缓存的 ClipRec 目录，默认导出目录仍为 `D:\downloads\ClipRec`；本次迁移未移动个人录屏或改变这些设置。

构建时可在新项目根目录打开 PowerShell，临时使用项目自带 Go。以下设置仅影响当前终端，不修改系统 PATH，也不联网安装依赖：

```powershell
$cliprecApp = (Resolve-Path .\src\app).Path
$cliprecTests = (Resolve-Path .\tests).Path
$env:PATH = "$cliprecApp\go\bin;$cliprecApp\tools;$env:PATH"
$env:GOTOOLCHAIN = 'local'
$env:GOPROXY = 'off'
$env:GOSUMDB = 'off'
$env:GOCACHE = Join-Path $cliprecTests '.cache\go-build'
$env:GOMODCACHE = Join-Path $cliprecTests '.cache\go-mod'
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$cliprecApp\构建.ps1"
```

构建依赖系统 .NET Framework 4.x C# 编译器，会在运行工程根更新 EXE/DLL 并生成 `build/`。构建入口通过 `Build-Interop.ps1` 将播放器与缩放代码预编译到现有DLL；修改这些C#源码后须重新构建，以保持源指纹一致。原有测试及迁移验证结果见 `tests/迁移验证记录.md`。原始使用说明、技术架构和开发迁移说明完整保存在 `docs/history/`。

## 目录说明

- `docs/` 存放需求分析、业务链路、技术架构、开发计划、重要决策和项目进度。
- `design/` 存放低保真 HTML 原型、高保真设计稿及项目设计资产。
- `src/` 存放现有完整运行与构建工程 `app/`，包括源码、脚本、素材及本地工具链。
- `tests/` 存放迁移文件核对、验证记录和本项目测试缓存；原测试保留在 `src/app/src/` 以维持相对依赖。
