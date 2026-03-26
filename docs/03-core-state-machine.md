# 阶段 C 实现说明：core 状态机

> 对应代码路径：`pkg/pbft/core/`  
> 依赖模块：`pkg/pbft/logstore/`、`pkg/pbft/types/`、`pkg/pbft/crypto/`  
> 涉及测试：`pkg/pbft/core/core_test.go`

## 1. 阶段目标

阶段C目标是把 PBFT 正常路径的状态转换落实到核心状态机：
- `PrePrepare -> Prepare -> Commit` 的本地处理流程。
- 基于 `logstore` 证书判定触发状态动作。
- 提供统一入口供后续节点编排层调用。

本阶段不接 transport，不做 view-change。

## 2. 设计思路

### 2.1 状态机与网络解耦
`core` 不直接发送网络消息，而是返回“可外发消息”：
- 接收端（后续 node/transport）拿到 `outbound` 后再决定广播。
- 保持核心逻辑纯净，便于单元测试。

### 2.2 两类入口
- `HandleClientRequest(operation []byte)`：primary 入口，生成 `PrePrepare`。
- `HandleConsensusMessage(env)`：共识消息入口，内部分发到：
  - `OnPrePrepare`
  - `OnPrepare`
  - `OnCommit`

### 2.3 幂等与去重策略
- `commitBroadcasted[key]`：保证每个 key 只外发一次本地 `Commit`。
- `executed[key]`：保证每个 key 本地只提交一次。
- 消息级去重继续由 `logstore.Add` 负责。

### 2.4 阶段C的 committed 语义
提交触发条件仍基于阶段B `CommittedLocal`：
- 先 prepared 成立。
- 再满足 `2f+1` commit。
- 达标后标记 `executed[key]=true`。

## 3. 核心流程

### 3.1 `HandleClientRequest`
1. 检查是否 primary。
2. 构造 `Request`，并打包 `PrePrepare` payload。
3. 计算 payload 的 digest。
4. 生成 `PrePrepare Envelope` 并写入 `logstore`。
5. 增加 `nextSeq`。

### 3.2 `OnPrePrepare`
1. 校验消息类型、来源必须是 primary、view 匹配。
2. 校验同 `(view,seq)` digest 冲突。
3. 写入 `logstore`。
4. 生成并返回本地 `Prepare`（同时写入 `logstore`）。

### 3.3 `OnPrepare`
1. 写入 prepare 投票。
2. 若未达到 `Prepared`，不产生动作。
3. 达到 `Prepared` 且尚未外发过 commit：
   - 生成本地 `Commit`
   - 写入 `logstore`
   - 返回该 commit 供外部广播

### 3.4 `OnCommit`
1. 写入 commit 投票。
2. 若已执行过该 key，直接返回 committed=true（幂等）。
3. 若 `CommittedLocal` 成立，标记 `executed` 并返回 committed=true。

## 4. 文件与接口

```text
pkg/pbft/core/
├── core.go      # 状态机与入口
└── core_test.go # 阶段C单元测试
```

关键接口：
- `New(Config) (*Core, error)`
- `HandleClientRequest([]byte) (types.Envelope, error)`
- `HandleConsensusMessage(types.Envelope) (*types.Envelope, bool, logstore.EntryKey, error)`
- `OnPrePrepare/OnPrepare/OnCommit`
- `IsCommitted(logstore.EntryKey) bool`

## 5. 测试流程与结果

执行命令：

```bash
cd /Users/ben/Projects/pbft
GOCACHE=/Users/ben/Projects/pbft/.cache/go-build /opt/homebrew/bin/go test ./...
```

阶段C关键覆盖：
- primary 可发起 request，non-primary 被拒绝。
- pre-prepare 必须来自 primary，且冲突 digest 被拒绝。
- prepared 达成后仅触发一次 commit 广播。
- commit 投票达 `2f+1` 后本地提交成立。
- dispatch 入口分发正确。

结果：
- `ok github.com/ben/pbft/pkg/pbft/core`
- 全量回归通过（`core/crypto/logstore/types`）。

## 6. 下一阶段衔接建议（阶段D）
- 抽象 `transport` 接口：`Broadcast/Send/RegisterHandler`。
- 优先实现 in-memory transport，接入 `HandleConsensusMessage`。
- 用 4 节点事件驱动测试跑通端到端正常路径。
