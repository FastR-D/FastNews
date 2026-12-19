# 多领域论文采集

`internal/jobs/PaperSource` 定义 `URLs` 与 `Fetch`：适配器只读取、分页、验证来源并返回记录，Pipeline 负责整批校验、原子落盘、稳定 ID 去重和目录刷新。`NewPaperSources` 为每个 Pipeline 创建独立注册表，可注入新适配器；新增会议在 `catalog.Conferences` 声明领域和默认 provider，在管理员采集计划中配置已核验年份。

| Provider | 来源与范围 |
| --- | --- |
| html | 安全会议的官方录用页 |
| dblp | ICSE、ASE、ISSTA 的会议书目；保留 venue，区分主会、Companion、Workshop 与未知轨道 |
| researchr | ICSE / FSE 2026 官方 Research 录用列表；仅解析 Accepted Papers 容器，保留作者、主页和单位，不将混合 session 中的其他轨道当成主会 |
| openreview | ICLR 精确 accepted venue ID、分页总数、作者 profile、keywords、presentation；拒绝跨会场记录 |
| iclr-proceedings | ICLR 官方论文集 2024–2026；校验主会 URL、年度和声明数量，可替代受限的 OpenReview API |
| pmlr | ICML 已核验卷 2022–2025，索引和 RSS 数量一致；保留完整原始摘要 |
| neurips-proceedings | NeurIPS 已核验卷 2022–2025，仅 conference 轨道；摘要逐篇补全并检查卷/PDF 身份 |

```bash
FASTNEWS_ROOT=/path/to/corpus ./bin/fastnews fetch-conf --conference icse --year 2026 --provider researchr --topic coding-agents
FASTNEWS_ROOT=/path/to/corpus ./bin/fastnews fetch-conf --conference fse --year 2026 --topic coding-agents
FASTNEWS_ROOT=/path/to/corpus ./bin/fastnews fetch-conf --conference ase --year 2025
FASTNEWS_ROOT=/path/to/corpus ./bin/fastnews fetch-conf --conference issta --year 2025
FASTNEWS_ROOT=/path/to/corpus ./bin/fastnews fetch-conf --conference iclr --year 2025 --provider iclr-proceedings
FASTNEWS_ROOT=/path/to/corpus ./bin/fastnews enrich-abstracts --conference iclr --year 2025 --topic coding-agents --all
FASTNEWS_ROOT=/path/to/corpus ./bin/fastnews enrich-abstracts --conference neurips --year 2025 --all
```

`fetch-conf --topic` 返回主题匹配数量，保留整个会议语料；它不是破坏性的采集过滤器。`enrich-abstracts --topic` 只补全该方向候选的摘要，省略则补全所有论文。管理员进程页的论文计划会补全最多 30 篇 Coding Agent 候选，下一次从未完成记录继续。资讯与论文可共用定时计划，任务互斥、可取消并保留进度和失败状态。DBLP / OpenReview 可能限流；失败不会伪造或清空已有记录。

## 识别与证据

大型会议索引与 PMLR 摘要 feed 的单次下载上限为 10 分钟、16 MiB，支持取消；其他单页请求仍为 45 秒。管理员整轮采集保留 30 分钟总时限，超时不会用半份响应覆盖已有语料。

三大会按 NeurIPS、ICML、ICLR 处理。`catalog/topics.go` 提供稳定、多标签方向：Coding Agents、代码生成、程序修复、测试、程序分析、仓库任务、评测、多智能体、工具调用、推理规划、检索记忆、对齐安全、强化学习、效率、多模态、生成模型、理论优化、图学习、机器人、AI for Science。

识别读取发布者的标题、摘要与关键词，不用生成摘要充当证据。每个标签附 `basis` 和原文片段；仅标题命中显示“候选”。Coding Agent 要求明确术语或同时包含智能体与软件任务信号，普通代码生成或交通多智能体不自动归入。该规则用于检索召回，不等于人工判定，也不保证召回所有相关工作。无命中保持未分类。主题分类与会议录用状态、轨道、报告总结状态是独立维度。

采集后原始论文立即可读。模型总结过期时回退到原文摘要，标为“原文摘要”，不会继续展示旧总结。`GET /api/papers` 支持 `domain`、`topic`、`track` 与现有会议/年份/类别联合过滤。

## 作者与机构

优先使用结构化作者 profile、ORCID、ROR、机构名称；旧档案支持分号分组的“姓名, 单位”格式。资料页按明确 profile URL 限定匹配；无标识符时仅按完整姓名汇总并提示可能同名。官网解析仅提取公开简介和论文/资料链接，ORCID 读公开 person 记录，ROR 读 v2 机构记录。可配置 `FASTNEWS_ORCID_TOKEN`（/read-public）；受限时保留来源跳转并显示读取失败。外链统一校验，主页抓取逐次 DNS/重定向检查，禁止内网地址。

Edge 中核对的官方来源：

- [ICSE 2026 Research Track](https://conf.researchr.org/track/icse-2026/icse-2026-research-track)
- [ICLR 官方论文集](https://proceedings.iclr.cc/)
- [ORCID 公开记录读取](https://info.orcid.org/documentation/api-tutorials/api-tutorial-read-data-on-a-record/)
- [ROR 单个机构记录接口](https://ror.readme.io/docs/api-single)

所有语料、摘要和报告都只写 `FASTNEWS_ROOT` 下的忽略目录；仓库不包含采集结果，发布包也不包含它们。测试使用小型合成数据和来源响应夹具。

历史作者文本支持「姓名（单位）」、括号内逗号/嵌套括号、多位作者共用末尾单位及分号分组。优先使用发布者原始作者字段，避免用生成总结中的人名推断身份。人名与单位独立链接；旧的机构作者链接在机构已有论文且没有同名学者时规范为机构路径。

## ICLR 2027 录用快照

管理员在「顶会报告 → 采集与整理」选择 ICLR，默认使用 2027 年录用快照与「采集 → 生成分类报告」。任务会重新校验并导入服务器预置的固定快照，按投稿主领域生成站内报告，不调用模型。可另选 OpenReview 实时接口或 AI 分类总结。快照不会随上游更新，不提供作者。报告按决定为 Accept 的论文统计，以有决定的投稿为分母，排除 Conditional Accept，保留论坛链接、许可、关键词和原始摘要。原文版权归各论文作者，数据来自 [nielsr 的公开 OpenReview 快照](https://huggingface.co/datasets/nielsr/iclr-2027-reviews/tree/2326cc2c1059e9ea8188fb7261a58d031c462ce4/data)。

新部署需先准备缓存。下载固定版本的 submissions.parquet 和 notes.parquet，在有 Python 3.10+ 和 pyarrow 的环境运行以下命令。脚本验证两份文件的 SHA256、投稿编号和论坛 ID，仅输出录用论文元数据，无需部署 Python 或评审原文。

```sh
python3 scripts/prepare-iclr2027.py submissions.parquet notes.parquet iclr_2027.jsonl
install -Dm600 iclr_2027.jsonl "$FASTNEWS_ROOT/top-conf/data/snapshots/iclr_2027.jsonl"
fastnews fetch-conf --conference iclr --year 2027 --provider iclr-snapshot
fastnews conference-report --conference iclr --year 2027
```

缓存缺失或校验失败会中止任务，不覆盖已有数据。Web 队列的 index 模式对应采集后直接生成报告，已有 AI 总结仍可用，其他论文显示原始摘要。大型报告保存论文标识和原文链接，阅读时从同一语料库加载摘要，迁移时需保留语料目录。
