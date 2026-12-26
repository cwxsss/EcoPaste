# 更新日志

## [2.0.4](https://github.com/cwxsss/EcoPaste/releases/tag/windows-v2.0.4) (2026-12-26)

### 🐛 问题修复

* 修复复制或粘贴后 Windows 剪贴板可能一直被占用的问题。 ([3a1a9d1f](https://github.com/cwxsss/EcoPaste/commit/3a1a9d1ff56f33ab7dba0dee658051b5f07b0a4e))
* 关闭双击操作后，单击即可立即复制或粘贴。修复面板弹窗偶尔无法点击的问题。 ([625e52c5](https://github.com/cwxsss/EcoPaste/commit/625e52c5c651c653804b086c3f099754453e9da5), [5b7f795e](https://github.com/cwxsss/EcoPaste/commit/5b7f795ec18cbb79293257d54b735cf4902a1431))
* 连续修改同一来源应用的采集规则时，按操作顺序保存，避免较早的设置覆盖最新选择。 ([6e8122bc](https://github.com/cwxsss/EcoPaste/commit/6e8122bc381fda42a48423af486c5d71d0129c73))

## [2.0.3](https://github.com/cwxsss/EcoPaste/releases/tag/windows-v2.0.3) (2026-12-24)

### ✨ 新功能

* Windows 版新增“登录后自动最小化”选项，默认开启。登录时自动启动 EcoPaste 后会在后台运行，关闭此选项则显示设置窗口。 ([a4639634](https://github.com/cwxsss/EcoPaste/commit/a46396349cd4b3fa9d93b69bf6c7d92529e63f4c))

## [2.0.2](https://github.com/cwxsss/EcoPaste/releases/tag/windows-v2.0.2) (2026-12-22)

### ✨ 新功能

* 每次复制或粘贴后立即将该条内容移到列表第一位（置顶条目保持在置顶区首位），并避免 Windows 快速连续复制时因时钟粒度导致顺序不变。 ([26714845](https://github.com/cwxsss/EcoPaste/commit/2671484502711f32857b77d8ff8b3720ba5b7301))
* 置顶面板粘贴时保持面板可见；新增设置窗口平滑缩放与切页淡入动画、富文本预览与图片尺寸缓存，并优化浅色模式面板文字对比度。 ([26714845](https://github.com/cwxsss/EcoPaste/commit/2671484502711f32857b77d8ff8b3720ba5b7301))
* 将检查更新源指向 `cwxsss/EcoPaste`。 ([26714845](https://github.com/cwxsss/EcoPaste/commit/2671484502711f32857b77d8ff8b3720ba5b7301))

### 🐛 问题修复

* 优化 Windows 剪贴板读取（先快照再解码 HTML/图片），支持原生 PNG 格式直存与 ANSI 文本回退，增强敏感内容检测并修复 Shell 文件图标提取。 ([26714845](https://github.com/cwxsss/EcoPaste/commit/2671484502711f32857b77d8ff8b3720ba5b7301))

## [2.0.1](https://github.com/cwxsss/EcoPaste/releases/tag/windows-v2.0.1) (2026-12-19)

### ✨ 新功能

* 新增 Windows 平台支持：EcoPaste 现已在 Windows 上原生运行，提供剪贴板面板、设置、历史分组与搜索、富文本预览、备注、来源应用规则、音效、备份恢复与更新检查 ([#1497](https://github.com/ayangweb/EcoPaste/pull/1497))

### 🐛 问题修复

* 修复 WebDAV 连接设置保存不完整、测试误报成功的问题。读取云端索引失败时停止上传，保护已有备份。 ([e6757258](https://github.com/cwxsss/EcoPaste/commit/e675725863bc863b3812f83c013665c37c21f920))
* fix(clipboard): 保留纯空白剪贴板内容 ([e13f4629](https://github.com/ayangweb/EcoPaste/commit/e13f4629183427b7d7dd87e764300035913d1a94))

## [2.0.0](https://github.com/ayangweb/EcoPaste/releases/tag/v2.0.0) (2026-12-15)

EcoPaste 2.0.0 是一次彻底重写：应用现在是使用 Go、NSGo 与 AppKit 开发的原生 macOS 程序。采集、搜索、预览与粘贴的主流程保持不变，变化集中在界面呈现、渲染方式与系统集成。

### ✨ 新功能

* 使用 Go、NSGo 与 AppKit 重写应用，不再依赖 WebView 与 Web 前端技术栈 ([d7e3113](https://github.com/ayangweb/EcoPaste/commit/d7e3113d1502419919e6e8bcb567dd59e2c8e3a9))
* 以原生面板取代 Web 界面：半透明材质、卡片式历史列表、独立分类栏展示「全部」「收藏」与分组，内容类型则收进筛选菜单 ([ef10a84](https://github.com/ayangweb/EcoPaste/commit/ef10a844a2cd1d396432dc73e265ad564a9a6bf5))
* 新增锚定所选行的原生预览浮层，纯文本、富文本、图片与文件都能在面板内直接预览，无需离开当前界面 ([753010c](https://github.com/ayangweb/EcoPaste/commit/753010c1545379c900328c070875c675aac80d4f))
* 新增原生设置窗口，以侧栏组织通用、外观、剪贴板、交互、数据与关于六个页面 ([ff500ab](https://github.com/ayangweb/EcoPaste/commit/ff500ab9de93593dd7fbb4744760493735adc622))
* 将成功、警告、错误与加载反馈统一为原生提示卡片，可堆叠并在悬停时展开 ([b9506ebc](https://github.com/ayangweb/EcoPaste/commit/b9506ebc019cdf2bb4c70c845529698d954c2fa7))
* 为每个应用分别设置剪贴板规则，可组合「不记录」「复制为纯文本」「粘贴为纯文本」「跳过敏感内容」与「禁用面板快捷键」等选项 ([c51a163](https://github.com/ayangweb/EcoPaste/commit/c51a163372485f0cb1c4f2a64939bea6dc56e5a2))
* 将更新检查交给 Sparkle，使用 EdDSA 签名的 appcast 与 macOS 标准更新流程 ([f7b96ad](https://github.com/ayangweb/EcoPaste/commit/f7b96ad1db04ce0802d115138d8fc47a738d9bf0))

### ⚠️ 升级说明

* EcoPaste 2.0.0 需要 macOS 13 Ventura 或更高版本，分别提供 Apple Silicon（arm64）与 Intel（x86_64）构建。
* Windows 与 Linux 不属于 2.0.0 的支持范围；两个平台计划在后续版本中基于同一套原生架构适配。
* 首次启动会自动导入已发布 1.x 版本的历史（含分组）、设置与应用排除规则，旧数据库归档在数据目录中；旧版 `.ecopastebak` 备份与窗口状态不会导入。
* 1.x 中的部分设置与操作已移除或改为固定行为：按类型采集的开关与采集顺序、悬停工具栏、中键动作、强制纯文本粘贴，以及设置搜索与恢复默认。
* 当前构建使用 ad-hoc 签名，未经过 Apple 公证。首次打开如被 macOS 拦截，请前往「系统设置 → 隐私与安全性 → 仍要打开」允许运行。
* 粘贴需要辅助功能权限；完全磁盘访问仅用于预览磁盘上的图片文件。
