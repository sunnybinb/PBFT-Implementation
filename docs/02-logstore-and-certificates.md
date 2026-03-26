# 阶段 B 实现说明：logstore 与证书判定

> 对应代码路径：`pkg/pbft/logstore/`  
> 涉及测试：`pkg/pbft/logstore/store_test.go`

## 1. 阶段目标

阶段B聚焦两个问题：
- 如何把共识消息按实例归档并去重。
- 如何基于 PBFT 阈值判定 `prepared` 与 `committed_local`。

本阶段不接入网络与状态机，只提供可被阶段C直接调用的日志与证书能力。

## 2. 设计思路

### 2.1 日志主键
使用 `EntryKey{View, Seq, Digest}` 唯一标识一个共识实例：
- `View`：视图编号。
- `Seq`：主节点分配的全局序号。
- `Digest`：请求摘要。

该主键可以直接承载 PBFT 的“同一序号同一摘要”约束。

### 2.2 阈值模型
`LogStore` 初始化时传入 `f`（可容忍 Byzantine 节点数）：
- 节点规模 `n = 3f + 1`
- `prepared` 需要 `2f` 条 `Prepare`（外加 1 条 `PrePrepare`）
- `committed_local` 需要在 `prepared` 成立基础上，再满足 `2f+1` 条 `Commit`

### 2.3 去重策略
针对同一 `EntryKey`：
- `Prepare`：按 `ReplicaID` 去重。
- `Commit`：按 `ReplicaID` 去重。
- `PrePrepare`：只接受第一条，后续同键重复消息忽略。

这样可以避免重复广播导致计票膨胀。

### 2.4 `Committed()` 的阶段性处理
PBFT 严格定义中的 `committed(m,v,n)` 涉及跨副本知识。阶段B先提供本地近似：
- `Committed(key)` 当前等价 `CommittedLocal(key)`。
- 后续在 view-change/checkpoint 完整化后替换为严格语义。

## 3. 核心流程

### 3.1 写入消息流程（`Add`）
1. 先执行 `Envelope.ValidateBasic()`。
2. 限定只接受 `PrePrepare/Prepare/Commit`。
3. 计算 `EntryKey` 并定位日志条目。
4. 根据消息类型写入对应桶（并执行按副本去重）。
5. 返回 `(key, added, err)` 给调用方。

### 3.2 证书判定流程
- `Prepared(key)`：
  - 必须存在 `PrePrepare`
  - 且 `Prepare` 票数 `>= 2f`
- `CommittedLocal(key)`：
  - 必须先满足 `Prepared(key)`
  - 且 `Commit` 票数 `>= 2f+1`

### 3.3 冲突检测
`HasDigestConflict(view, seq, digest)`：
- 若同一 `(view,seq)` 已存在不同 `digest`，返回 `true`。
- 供后续状态机拒绝冲突提案使用。

## 4. 代码结构

```text
pkg/pbft/logstore/
├── store.go      # LogStore、EntryKey、阈值与证书判定
└── store_test.go # 阶段B单元测试
```

## 5. 测试流程与结果

执行命令：

```bash
cd /Users/ben/Projects/pbft
mkdir -p .cache/go-build
GOCACHE=/Users/ben/Projects/pbft/.cache/go-build /opt/homebrew/bin/go test ./...
```

关键覆盖点：
- `f` 参数非法值校验。
- `prepared` 阈值（必须有 pre-prepare 且准备票数达标）。
- `committed_local` 阈值（准备达标 + 提交票数达标）。
- 同副本重复投票不重复计数。
- 无 pre-prepare 时，prepared/committed_local 必须失败。
- 同 `(view,seq)` 不同摘要冲突检测。
- 非共识消息类型在 `Add` 入口被拒绝。

测试结果：
- `ok github.com/ben/pbft/pkg/pbft/logstore`
- 全量回归同样通过：`crypto`、`types`、`logstore`。

## 6. 下一阶段衔接建议（阶段C）
- 在 `core` 中将每条共识消息先写入 `logstore.Add`。
- 每次写入后按顺序触发：
  - `Prepared(key)` 判定是否广播 `Commit`
  - `CommittedLocal(key)` 判定是否进入执行阶段
- 引入最小事件循环（in-memory）验证状态转移闭环。
