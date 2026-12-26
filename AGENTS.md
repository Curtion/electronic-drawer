## Agent skills

### Issue tracker

本仓库的 issue 和 spec 以本地 Markdown 文件存放在 `.scratch/` 目录下。详见 `docs/agents/issue-tracker.md`。

### Triage labels

使用 5 个默认 triage 标签（`needs-triage`、`needs-info`、`ready-for-agent`、`ready-for-human`、`wontfix`）。详见 `docs/agents/triage-labels.md`。

### Domain docs

采用单上下文（single-context）布局（根目录 `GLOSSARY.md` 与 `docs/adr/`）。详见 `docs/agents/domain.md`。

## 测试

运行 `pwsh -File scripts/test.ps1`。

- 仅运行指定测试：`pwsh -File scripts/test.ps1 -Run <模式> [-Packages <包路径>]`
