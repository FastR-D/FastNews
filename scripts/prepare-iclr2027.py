"""Build the pinned public OpenReview decision cache. Requires pyarrow."""
import hashlib
import json
import sys
from collections import Counter
from pathlib import Path

import pyarrow.parquet as pq


AREA_LABELS = {
    'foundation or frontier models, including LLMs': '基础与前沿模型（含大语言模型）',
    'applications to computer vision, audio, language, and other modalities': '视觉、音频与语言等多模态应用',
    'alignment, fairness, safety, privacy, and societal considerations': '对齐、公平、安全、隐私与社会影响',
    'datasets and benchmarks': '数据集与基准',
    'generative models': '生成模型',
    'reinforcement learning': '强化学习',
    'applications to robotics, autonomy, planning': '机器人、自主系统与规划',
    'unsupervised, self-supervised, semi-supervised, and supervised representation learning': '表征学习',
    'applications to physical sciences (physics, chemistry, biology, etc.)': '物理、化学与生物等科学应用',
    'interpretability and explainable AI': '可解释性与可解释人工智能',
    'optimization': '优化',
    'learning theory': '学习理论',
    'transfer learning, meta learning, and lifelong learning': '迁移、元学习与持续学习',
    'other topics in machine learning (i.e., none of the above)': '其他机器学习主题',
    'learning on time series and dynamical systems': '时间序列与动力系统',
    'learning on graphs and other geometries & topologies': '图、几何与拓扑学习',
    'probabilistic methods (Bayesian methods, variational inference, sampling, UQ, etc.)': '概率方法与不确定性量化',
    'applications to neuroscience & cognitive science': '神经科学与认知科学应用',
    'infrastructure, software libraries, hardware, systems, etc.': '基础设施、软件、硬件与系统',
    'neurosymbolic & hybrid AI systems (physics-informed, logic & formal reasoning, etc.)': '神经符号与混合人工智能',
    'causal reasoning': '因果推理',
}


def batches(path, digest, columns):
    with open(path, 'rb') as source:
        checksum = hashlib.sha256()
        while block := source.read(1 << 20):
            checksum.update(block)
        if checksum.hexdigest() != digest:
            raise ValueError(f'Unexpected snapshot: {path}')
        source.seek(0)
        for batch in pq.ParquetFile(source).iter_batches(batch_size=4096, columns=columns):
            yield from batch.to_pylist()


def main(submissions, notes, output):
    decisions = {}
    for row in batches(notes, 'cea817686e92f2eb56ee10b8baeea54807c13550d0d25a41626b30e4c9f84071',
                       ['kind', 'invitation', 'content', 'forum_id', 'submission_number']):
        if row['kind'] != 'decision':
            continue
        key = row['forum_id']
        if key in decisions or row['invitation'] != 'Decision':
            raise ValueError(f'Invalid decision: {key}')
        decisions[key] = (row['submission_number'], json.loads(row['content'])['decision'])

    counts = Counter()
    area_decisions = Counter()
    papers = []
    for row in batches(submissions, 'fb48d56575fa4fa278a74024fb57425d4633539df30bf77d6bbf5fdadebe7da7',
                       ['id', 'number', 'venue_id', 'status', 'forum_url', 'title', 'abstract',
                        'keywords', 'primary_area', 'license']):
        if row['venue_id'] != 'ICLR.cc/2027/Conference':
            raise ValueError('Wrong conference')
        if row['status'] != 'Submission':
            counts[row['status']] += 1
            continue
        number, decision = decisions.pop(row['id'])
        if number != row['number']:
            raise ValueError('Submission number mismatch')
        counts[decision] += 1
        area_decisions[row["primary_area"]] += 1
        if decision == 'Accept':
            papers.append(dict(row, decision=decision))
    print(counts, len(decisions))
    if decisions or sum(counts.values()) != 42762:
        raise ValueError('Incomplete snapshot')
    with open(output, 'wb') as dest:
        for paper in sorted(papers, key=lambda p: p['id']):
            paper["area_decided"] = area_decisions[paper["primary_area"]]
            paper["area_zh"] = AREA_LABELS[paper["primary_area"]]
            dest.write((json.dumps(paper, ensure_ascii=False, sort_keys=True) + '\n').encode())


if __name__ == '__main__':
    main(*sys.argv[1:])
