# 领域文档（Domain Docs）

规范工程技能在探索代码库时如何读取与遵循本仓库的领域文档。

## 探索代码前先阅读

- 仓库根目录的 **`GLOSSARY.md`**，或
- 若根目录存在 **`GLOSSARY-MAP.md`**：它指向各上下文各自的 `GLOSSARY.md`，阅读与当前主题相关的所有词汇表。
- **`docs/adr/`**：阅读与即将改动区域相关的 ADR。在多上下文仓库中，同时检查 `src/<context>/docs/adr/` 下的上下文级决策记录。

如果上述任何文件尚未存在，**静默继续即可**。不要提醒它们缺失，也不要建议提前创建。当术语或架构决策真正敲定时，`/domain-modeling` 技能（可通过 `/grill-with-docs` 和 `/improve-codebase-architecture` 触发）会按需延迟创建它们。

## 文件结构

单上下文仓库（大多数仓库，包括本仓库）：

```
/
├── GLOSSARY.md
├── docs/adr/
│   ├── 0001-event-sourced-orders.md
│   └── 0002-postgres-for-write-model.md
└── src/
```

多上下文仓库（根目录存在 `GLOSSARY-MAP.md`）：

```
/
├── GLOSSARY-MAP.md
├── docs/adr/                          ← 系统级决策
└── src/
    ├── ordering/
    │   ├── GLOSSARY.md
    │   └── docs/adr/                  ← 上下文级决策
    └── billing/
        ├── GLOSSARY.md
        └── docs/adr/
```

## 遵循词汇表中的术语

当输出中涉及领域概念（如 issue 标题、重构提案、假设分析、测试命名）时，使用 `GLOSSARY.md` 中定义的标准术语，不要偏离到词汇表明确避免使用的同义词。

如果所需的领域概念尚未出现在词汇表中，这通常意味着：要么你引入了项目未使用的表述（需要重新斟酌），要么词汇表存在真实缺口（记录下来，供 `/domain-modeling` 补充）。

## 标出 ADR 冲突

如果你的输出与既有 ADR 相矛盾，请明确指出，而不要静默覆盖：

> _与 ADR-0007（事件溯源订单）冲突，但值得重新讨论，因为……_
