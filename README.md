# JingHua

基于 [MyGo](https://mygo.run/zh/docs/getting-started)（`github.com/egoist/mygo` v1.0.0-beta.13）的跨平台图片管理桌面应用，前端为 Vite + TypeScript。

目前已实现图片文件夹的授权，以及三栏浏览（文件夹树、图片列表或大图、图片详情）、加载子文件夹图片、Tag（添加、批量添加、多选筛选、管理、导出 XMP）、图片编辑（旋转、翻转、裁剪）与版本管理，以及 ComfyUI 图片工作流信息读取（提取提示词/模型/LoRA/采样参数、查看完整工作流 JSON、复制与导出）；
分类、敏感图片隐藏、图片反推（调用 API）
和远程图片（SMB、WebDAV、NAS）尚未实现。

## 环境

- Go 1.27+
- Bun
- `go tool mygo doctor` 检查本机依赖

## 目录结构

```
main.go          应用：窗口，以及页面可调用的 Go 代码（Library）
permissions.go   macOS 完全磁盘访问权限的检测与引导（Permissions）
e2e.go           端到端测试入口（仅 -tags e2e 时编译）
internal/
  prompts/       提示词的保存，及其测试
  atomicfile/    一步替换文件，避免写到一半
  ai/            AI 服务商的配置与连接测试，及其测试
  catalog/       图片信息（Tag、版本）的 SQLite 数据库、XMP 导出，及其测试
  comfyui/       ComfyUI 图片工作流（PNG/WebP/JPEG）读取与参数提取，及其测试
  edit/          旋转、翻转、裁剪 JPEG 和 PNG，及其测试
  thumbnail/     缩略图的生成与缓存，及其测试
  library/       已授权文件夹的保存与读写检查、目录浏览、向页面提供图片和系统的文件夹图标，及其测试
go.mod           MyGo CLI 以 Go tool 方式固定版本（go tool mygo）
mygo.config.ts   应用名称、identifier、版本与构建配置
package.json     脚本与前端依赖
index.html       页面
src/
  main.ts        设置弹窗与访问授权
  browser.ts     三栏浏览
  editor.ts      编辑图片，存为新版本
  crop.ts        旋转、翻转、裁剪的计算
  versions.ts    图片详情：版本列表，切换当前版本
  comfyui.ts     图片详情：ComfyUI 工作流摘要、完整 JSON 弹窗与复制/导出
  tags.ts        Tag 列表、颜色与导出
  tagpicker.ts   选择要添加的 Tag：按分组点选或拖拽，列表和图片详情共用
  tageditor.ts   图片详情：图片的 Tag，移除与添加
  rightbar.ts    右侧栏的展开与收起
  selection.ts   图片多选；右侧栏：批量添加 Tag
  filter.ts      右侧栏：按 Tag 筛选当前列表
  tagmanager.ts  Tag 管理弹窗：按分组展示，新建、搜索、编辑（名称、分组、颜色）、合并、删除
  colorpicker.ts Tag 的选色：预设、随机，或用选色盘和 RGB 取任意颜色
  ai.ts          设置弹窗：AI 服务商
  prompts.ts     设置弹窗：提示词
  purposes.ts    AI 服务商和提示词共用的用途导航：图像反推、图像编辑
  modelpicker.ts AI 服务商的模型：下拉多选，也可输入
  dom.ts         创建元素等小工具
  i18n.ts        页面静态文字的翻译
  locales.ts     词条的类型化函数（mygo generate 生成）
  model.ts       排序、格式化等与页面无关的逻辑
  style.css
  mygo.ts        Go 绑定的类型化客户端（mygo generate 生成）
tests/           前端单元测试与端到端测试
vite.config.ts
tsconfig.json
locales/         界面文案，每种语言一个 JSON
resources/
  icon.png       应用图标（1024×1024）
  darwin/        macOS 系统权限说明的翻译
```

## 常用命令

```bash
bun install          # 安装前端依赖
bun run dev          # 开发：构建并启动，修改后自动重建
bun run build        # 打包到 build/<os>-<arch>/
bun run generate     # 重新生成 src/mygo.ts
bun run typecheck
bun run test         # Go 与前端单元测试
bun run test:e2e     # 端到端测试：启动开发版应用，使用独立的数据目录
```

## 说明

npm 上的 `mygo-cli` 目前只发布到 1.0.0-beta.10，落后于 Go 模块的 beta.13。
因此本项目不使用 npm 版 CLI，而是在 `go.mod` 中以 `tool` 固定 CLI 版本，
`package.json` 的脚本调用 `go tool mygo ...`；`mygo.config.ts` 也因此直接导出对象，
不再 `import { defineConfig } from "mygo-cli"`。升级 MyGo：

```bash
go get github.com/egoist/mygo@<版本>
go get -tool github.com/egoist/mygo/cmd/mygo@<版本>
bun add mygo-runtime@<版本>
```

## 界面语言

支持简体中文和英语，跟随系统语言：取系统语言列表中第一个支持的，都不支持时显示英语。

文案都在 `locales/en.json`（源语言）和 `locales/zh-Hans.json`，格式为 ICU MessageFormat。
新增文案：在两个文件里加同名的键，运行 `bun run generate`，然后在 Go 中调用 `locales.Xxx()`、
在页面中调用 `messages.xxx()`，或在 `index.html` 里写 `data-t="xxx"`。
生成的 `locales/catalog_gen.go` 和 `src/locales.ts` 需要一起提交。

macOS 请求文件夹权限时的说明不在词条里：英文在 `mygo.config.ts`，中文在
`resources/darwin/zh-Hans.lproj/InfoPlist.strings`。

用指定语言试运行：`bun run dev -lang en`；`-lang en-XA` 可检查漏翻译的文字。

## 图片信息的存储

Tag（及其分组、颜色）保存在用户数据目录的 `catalog.db`（SQLite），不修改图片。图片在应用外移动或改名后，
按内容哈希找回。表结构只通过在 `internal/catalog/catalog.go` 的 `migrations` 末尾追加来升级。

“导出 XMP”把 Tag 写到图片旁的 `<图片文件名>.xmp`（如 `a.jpg.xmp`），不覆盖其他软件生成的文件。
按钮目前隐藏，恢复时把 `src/tags.ts` 的 `showExport` 改为 `true`。

`mygo generate` 和 `mygo dev` 会先运行一遍 `main()`，所以 `App.Run` 之前不要写磁盘。

## 图片的版本

在 JingHua 中编辑图片不改动原文件，而是在同一文件夹存一个新文件：`a.jpg` 的版本为 `a_v1.jpg`、`a_v2.jpg`……
遇到同名文件就用下一个编号，不覆盖。

- 列表中一组版本只显示“当前版本”，并标出版本数；Tag 的计数和筛选也只算当前版本。新版本自动成为当前版本，
  在图片详情中可以改为任一版本，不改动文件。
- 每个版本有自己的 Tag，创建时复制原图的 Tag，之后互不影响。
- 其他软件生成的文件都是独立的图片。某个版本被其他软件修改后，就脱离这一组，成为独立的图片，Tag 保留。
- 原图被其他软件覆盖或删除后，JingHua 无法恢复。
- 只能编辑 JPEG 和静态 PNG。JPEG 以质量 95 重新压缩，保留色彩配置和 EXIF，但去掉其中的缩略图。

## AI 服务商

在“设置 › AI Provider”中配置，供图片反推使用（反推尚未实现）。支持 OpenAI 及兼容接口、Anthropic、Gemini。
配置保存在用户数据目录的 `ai.json`；API Key 保存在系统钥匙串（`mygo.Secrets`），不写入文件，也不传回页面，
并且只发给填写它时的那台服务器。“测试连接”只读取模型列表，不发送图片。

## 缩略图

列表显示长边 480 像素的缩略图，首次需要时生成，存放在系统的应用缓存目录下的 `thumbnails/`
（上限 1 GB，先清理最久未用的），可随时删除。图片的路径、大小或修改时间变化后会重新生成。
HEIC、HEIF、AVIF 在 macOS 上由系统自带的 `sips` 转换；其他系统上，以及无法解码的图片，直接显示原图。
改变生成方式时，把 `internal/thumbnail/thumbnail.go` 中的 `version` 加一。

## 许可证

GPL-3.0，见 [LICENSE](LICENSE)。
