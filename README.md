# Agent Skills

一组面向 Codex 的工程 Skill。每个 Skill 都是独立目录，核心说明位于各自的 `SKILL.md`。

## 可用 Skill

| Skill | 用途 |
| --- | --- |
| [`review-code`](review-code/SKILL.md) | 审查工作区、提交、分支、补丁或 PR 中的代码变更，识别具体缺陷、代码安全风险、兼容性问题和关键测试缺口。 |
| [`simplify-code`](simplify-code/SKILL.md) | 在保留行为、公开契约和安全边界的前提下，删除不必要的抽象、分支、状态、间接层、配置和依赖。 |
| [`factory`](factory/SKILL.md) | 用 `factory_board` 分支上 `.factory/` 目录中的 Markdown 文件管理功能和问题，由编码代理完成构建、审查和合并。 |
| [`ui-craft`](ui-craft/SKILL.md) | 打磨 Web 界面的细节：对齐设备像素的细线、平滑移动的选中高亮、渐隐的滚动边缘、菜单和对话框的进出动画、统一的控件高度、焦点环与性能。 |

### `review-code`

- 只报告能够由代码、测试或权威资料验证的问题。
- 每条 finding 必须给出具体的触发条件和错误结果示例。
- 安全审查只覆盖变更涉及的代码和构建逻辑，不检查 DNS 等外部基础设施。
- 依赖变更只检查具体的构建、API 和运行时兼容性回归；不做供应链安全审计、依赖漏洞扫描或安全公告查询。
- 默认只审查，不修改文件、提交代码、推送分支或发布评论。

安全检查细则见 [`security-review.md`](review-code/references/security-review.md)。

### `simplify-code`

- 先确定必须保留的行为、接口、数据和安全属性。
- 删除没有实际职责的薄包装、单实现抽象、重复状态、重复规则和无依据的扩展点。
- 不以减少行数为目标，也不把复杂性转移到更隐蔽的表达式或更宽泛的抽象中。
- 修改正式代码逻辑前，先用测试固定现有行为；修改后运行相关检查。

### `factory`

- 每个条目是一个 Markdown 文件，所在的目录就是它的进度：`new/` → `review/` → `ready/` → `done/`。
- build 构建 `new/` 中的一个条目并移入 `review/`；review 审查 `review/` 中的一个条目，没有 P0 或 P1 问题时移入 `ready/`，有问题且轮次低于 `max_rounds` 时退回 `new/`，由下一次 build 继续修复，达到上限后留在 `review/` 等所有者决定。
- ship 在所有者确认后，或由定时任务（`ITEMS: auto`）自动处理 `ready/` 中审查仍然有效的条目：依次执行 `ship` 中的动作，默认是合并进目标分支、打新标签、推送目标分支，然后移入 `done/`。自动 ship 中合并冲突或测试失败的条目退回 `review/`。定时任务示例见 [`ship-cron.md`](factory/references/ship-cron.md)。
- 对代理说 “factory clean”，它会列出 factory 在本机留下、可以删除的内容（临时目录和零散文件、已完成条目的 worktree 和已合并的本地分支、`/tmp` 中的残留、旧布局留下的目录）及其大小，经你确认后才删除。无法确认属于 factory 的 `/tmp` 文件和共享缓存不会列出。
- 运行目录默认在 `~/.factory`。在任务中设置 `ROOT`（如 `/opt/factory`）可让本机所有用户共用同一套运行目录，一个用户的锁也会挡住其他用户对同一仓库的同类运行；需要一个共享的用户组，设置方法见 skill 中的 Shared root。
- 目标分支由 `.factory/factory.toml` 中的 `base` 决定，默认是 `master`。构建从这个分支开始，ship 也合并进这个分支。

要让完成的条目合并进 `develop` 而不是 `master`，在该仓库看板的 `factory.toml` 中设置：

```toml
base = "develop"
```

`base` 对整个仓库生效，不能为单个条目另行指定。修复轮次、ship 动作和看板形式也在这里设置：

```toml
max_rounds = 3                       # 默认 1：每次 P0/P1 审查都等所有者决定
ship = ["merge", "tag", "push"]      # 默认值；去掉 tag 不打标签，去掉 push 只检查不推送；加上 clean 删除已合并的 factory/ 分支
board = "web"                        # 默认值；web 由 board-pages.yml 发布到 GitHub Pages，text 由 factory 写入 .factory/board.txt，off 都不生成
```

新标签在最高的 `vX.Y.Z` 标签上把补丁号加一，没有时从 `v0.1.0` 开始。全部配置项见 [`factory.toml`](factory/references/factory.toml)。

配套只读 CLI / TUI 管理工具位于 [`factory-cli`](factory-cli/README.md)（基于 Go + Bubble Tea），可在不切换工作区的前提下自动发现 `factory_board` 分支、查看各阶段任务与详情并后台自动刷新。在 `~/.config/factory-cli/config.toml` 里按仓库配置 webhook（例如 Grok bot 的 channel URL）后，刷新看到任务移动或内容更新时，会把变更 POST 给该仓库的全部 webhook，并在界面上显示送达或失败原因。

## 安装

Codex 可以从 `~/.codex/skills` 加载个人 Skill。在本仓库根目录执行：

```bash
mkdir -p ~/.codex/skills
cp -R review-code simplify-code ~/.codex/skills/
```

只需要其中一个 Skill 时，仅复制对应目录。

## 使用

Codex 可以根据 Skill 的描述自动选择，也可以在提示词中显式调用：

```text
$review-code 审查当前工作区相对 master 的变更。

$simplify-code 在不改变行为的前提下简化 src/example.go。
```

更多格式与工作方式见 [Codex Skills 官方文档](https://developers.openai.com/plugins/concepts/skills)。
