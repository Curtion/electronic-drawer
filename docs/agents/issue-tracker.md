# Issue tracker：本地 Markdown

本仓库的 issue 和 spec 以 Markdown 文件形式存放在 `.scratch/` 目录下。

## 约定

- 每个特性独占一个目录：`.scratch/<feature-slug>/`
- 需求规格（spec）存放于 `.scratch/<feature-slug>/spec.md`
- 实现类 issue 按单张工单独立建文件，路径为 `.scratch/<feature-slug>/issues/<NN>-<slug>.md`（从 `01` 开始编号），不要合并成单个工单汇总文件
- 分诊（triage）状态记录在每个 issue 文件顶部的 `Status:` 行中（具体角色对应的标签名见 `triage-labels.md`）
- 评论与讨论记录追加到文件末尾的 `## Comments` 标题下

## 当技能要求“发布到 issue tracker”时

在 `.scratch/<feature-slug>/` 下创建新文件（目录不存在时自动创建）。

## 当技能要求“获取相关工单”时

读取对应路径的文件。用户通常会直接提供文件路径或 issue 编号。

## Wayfinding 操作

供 `/wayfinder` 使用。**地图（map）** 为单个文件，每张**子工单（child ticket）** 对应一个独立文件。

- **地图（Map）**：`.scratch/<effort>/map.md`（包含 Notes / Decisions-so-far / Fog 正文）。
- **子工单（Child ticket）**：`.scratch/<effort>/issues/NN-<slug>.md`（从 `01` 开始编号），正文记录待解决的问题。顶部使用 `Type:` 行标注工单类型（`research` / `prototype` / `grilling` / `task`），使用 `Status:` 行标注状态（`claimed` / `resolved`）。
- **阻塞关系（Blocking）**：在文件顶部使用 `Blocked by: NN, NN` 行声明前置依赖。当所列出的所有文件状态均为 `resolved` 时，该工单解除阻塞。
- **前沿扫描（Frontier）**：扫描 `.scratch/<effort>/issues/` 下仍处于打开、未阻塞且未被认领的文件，按编号最靠前者优先。
- **认领（Claim）**：在开始任何工作前，先将 `Status:` 设为 `claimed` 并保存。
- **解决（Resolve）**：在文件末尾的 `## Answer` 标题下追加结论，将 `Status:` 设为 `resolved`，随后在 `map.md` 的 `## Decisions so far` 标题下补充上下文指针（要点概括 + 链接）。
