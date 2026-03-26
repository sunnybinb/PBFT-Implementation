# PBFT Implementation

## 项目目标与范围
- 目标: 使用 Go 实现基础 PBFT 共识算法，优先保证协议正确性和可读性。
- 范围: 当前已完成阶段A、阶段B与阶段C。阶段A覆盖 `types + crypto`，阶段B覆盖 `logstore + 证书判定`，阶段C覆盖 `core` 状态机正常路径。
- 非目标: 当前不实现网络、三阶段状态机执行、view-change 完整流程和持久化恢复。

## 当前阶段状态

| 阶段 | 目标 | 状态 | 完成日期 | 负责人 |
|---|---|---|---|---|
| 阶段A | types + crypto | 已完成（本机测试 3 轮通过） | 2026-03-01 | Codex |
| 阶段B | logstore + quorum 判定 | 已完成（本机测试通过） | 2026-03-01 | Codex |
| 阶段C | core 状态机 | 已完成（本机测试通过） | 2026-03-01 | Codex |
| 阶段D | transport 抽象 + inmem | 未开始 | - | - |

## 阶段A：types + crypto

### 目标
- 定义 PBFT 正常路径消息类型：`Request`, `PrePrepare`, `Prepare`, `Commit`, `Reply`。
- 定义统一 `Envelope` 元数据：`type/view/seq/digest/replica_id/timestamp/payload/signature`。
- 提供 `sha256` 摘要、`ed25519` 签名验签能力。
- 提供结构化消息签名路径：`CanonicalBytes(Envelope)` + `SignEnvelope/VerifyEnvelope`。

### 设计决策（含为何不选其他方案）
- 采用 JSON 作为阶段A编解码格式。
  - 原因: 零依赖、可读性高、便于早期调试。
  - 未选 protobuf: 阶段A聚焦接口与正确性，避免过早引入 IDL 与生成代码流程。
- 使用 canonical envelope bytes 进行结构化签名。
  - 原因: 避免签名字段参与签名造成循环依赖，并保证签名输入稳定。
- 在 `Envelope.ValidateBasic` 做基础字段校验。
  - 原因: 尽早拒绝无效消息，减少后续状态机分支复杂度。

### 数据结构与接口
- `pkg/pbft/types`
  - `type MessageType int`
  - `type Envelope struct { Type MessageType; View uint64; Seq uint64; Digest []byte; ReplicaID uint64; Timestamp int64; Payload []byte; Signature []byte }`
  - `MarshalMessage(any) ([]byte, error)`
  - `UnmarshalMessage([]byte, any) error`
  - `CanonicalBytes(env Envelope) ([]byte, error)`
- `pkg/pbft/crypto`
  - `Hash(data []byte) [32]byte`
  - `GenerateKeyPair() (pub ed25519.PublicKey, priv ed25519.PrivateKey, err error)`
  - `Sign(priv ed25519.PrivateKey, data []byte) ([]byte, error)`
  - `Verify(pub ed25519.PublicKey, data []byte, sig []byte) bool`
  - `SignEnvelope(priv ed25519.PrivateKey, env types.Envelope) ([]byte, error)`
  - `VerifyEnvelope(pub ed25519.PublicKey, env types.Envelope) (bool, error)`

### 实现清单（文件级）
- `go.mod`
- `pkg/pbft/types/message.go`
- `pkg/pbft/types/codec.go`
- `pkg/pbft/types/message_test.go`
- `pkg/pbft/crypto/hash.go`
- `pkg/pbft/crypto/sign.go`
- `pkg/pbft/crypto/crypto_test.go`

### 测试清单（通过/失败原因）
- `pkg/pbft/types/message_test.go`
  - 覆盖: 各消息 round-trip、Envelope 必填字段校验、canonical bytes 忽略 signature。
- `pkg/pbft/crypto/crypto_test.go`
  - 覆盖: 正确签名、篡改失败、错误公钥失败、Envelope 签名后核心字段变更失败。
- 执行命令:
  - `go test ./...`
  - `go test ./...`（第2次）
  - `go test ./...`（第3次）
- 当前结果:
  - 第1次: `ok github.com/ben/pbft/pkg/pbft/crypto`，`ok github.com/ben/pbft/pkg/pbft/types`
  - 第2次: 两个包均通过（cached）
  - 第3次: 两个包均通过（cached）

### 已知限制
- 编解码仅 JSON，未定义 protobuf 兼容层。
- 尚未引入证书体系/密钥轮换，仅支持本地静态密钥。
- 消息类型尚未扩展 `ViewChange/NewView/Checkpoint`。

### 风险与下一步
- 风险: 阶段A单元测试已通过；后续主要风险转移到阶段B（日志聚合、quorum 判定）与阶段间接口稳定性。
- 下一步: 进入阶段B，实现 `logstore + prepared/committed` 判定并增加对应组件测试。

## 阶段B：logstore + 证书判定

### 目标
- 实现按 `(view, seq, digest)` 聚合 PBFT 共识消息。
- 实现消息去重（同一副本重复 `Prepare/Commit` 不重复计票）。
- 实现 `prepared` 与 `committed_local` 证书判定。
- 提供阶段B可用的 `committed` 本地近似实现（先等价于 `committed_local`）。

### 设计决策（含为何不选其他方案）
- 使用 `EntryKey{View, Seq, Digest}` 作为日志主键。
  - 原因: 直接对齐 PBFT 正常路径中的唯一共识实例。
- `LogStore.New(f)` 接受容错参数 `f`，由 `f` 推导阈值。
  - `prepare quorum = 2f`
  - `commit quorum = 2f+1`
  - 原因: 保持阈值逻辑集中，避免业务层散落硬编码。
- `Committed()` 在阶段B中先作为 `CommittedLocal()` 的别名。
  - 原因: 完整 `committed(m,v,n)` 依赖跨副本知识，需后续阶段结合 view-change/checkpoint 扩展。
- 增加 `HasDigestConflict(view,seq,digest)`。
  - 原因: 为后续核心状态机提前暴露冲突检测能力，防止同序号多摘要分叉。

### 数据结构与接口
- `pkg/pbft/logstore`
  - `type EntryKey struct { View uint64; Seq uint64; Digest string }`
  - `func New(f int) (*LogStore, error)`
  - `func (s *LogStore) Add(env types.Envelope) (EntryKey, bool, error)`
  - `func (s *LogStore) Prepared(key EntryKey) bool`
  - `func (s *LogStore) CommittedLocal(key EntryKey) bool`
  - `func (s *LogStore) Committed(key EntryKey) bool`
  - `func (s *LogStore) Stats(key EntryKey) (hasPrePrepare bool, prepares int, commits int)`
  - `func (s *LogStore) HasDigestConflict(view uint64, seq uint64, digest []byte) bool`

### 实现清单（文件级）
- `pkg/pbft/logstore/store.go`
- `pkg/pbft/logstore/store_test.go`

### 测试清单（通过/失败原因）
- `pkg/pbft/logstore/store_test.go`
  - 覆盖: 参数校验、prepared 阈值、committed_local 阈值、重复消息去重、缺失 pre-prepare、digest 冲突检测、不支持消息类型拦截。
- 执行命令:
  - `GOCACHE=/Users/ben/Projects/pbft/.cache/go-build /opt/homebrew/bin/go test ./...`
- 当前结果:
  - `ok github.com/ben/pbft/pkg/pbft/crypto`
  - `ok github.com/ben/pbft/pkg/pbft/logstore`
  - `ok github.com/ben/pbft/pkg/pbft/types`

### 已知限制
- `Committed()` 当前为本地近似，不代表 PBFT 论文中的全局 `committed` 语义。
- 暂未实现日志裁剪和水位线（low/high watermark）。

### 风险与下一步
- 风险: 若后续 `core` 引入不同消息路由策略，可能需要补充更细粒度冲突索引。
- 下一步: 进入阶段C，实现核心状态机与 logstore 的联动（`OnPrePrepare/OnPrepare/OnCommit`）。

## 阶段C：core 状态机

### 目标
- 实现 `OnPrePrepare/OnPrepare/OnCommit` 三阶段状态转移。
- 提供统一入口 `HandleClientRequest/HandleConsensusMessage`。
- 与 `logstore` 联动实现 prepared/committed_local 驱动的动作触发。

### 设计决策（含为何不选其他方案）
- `core` 仅负责状态转换与动作产出，不直接依赖网络发送。
  - 原因: 阶段D才引入 transport，实现层次解耦。
- `HandleConsensusMessage` 返回“可选外发消息 + 是否提交 + key”。
  - 原因: 便于 in-memory 测试事件循环，后续节点编排可直接消费。
- `OnPrepare` 在首次 `prepared` 成立时只广播一次本地 `Commit`（通过 `commitBroadcasted` 去重）。
  - 原因: 防止重复触发导致消息风暴。
- `OnCommit` 通过 `executed` 保证本地提交幂等。
  - 原因: 重复 commit 消息不会重复执行。

### 数据结构与接口
- `pkg/pbft/core`
  - `type Config struct { ReplicaID, PrimaryID uint64; F int; InitialView uint64; Clock func() int64 }`
  - `func New(cfg Config) (*Core, error)`
  - `func (c *Core) HandleClientRequest(operation []byte) (types.Envelope, error)`
  - `func (c *Core) HandleConsensusMessage(env types.Envelope) (outbound *types.Envelope, committed bool, key logstore.EntryKey, err error)`
  - `func (c *Core) OnPrePrepare(env types.Envelope) (*types.Envelope, logstore.EntryKey, error)`
  - `func (c *Core) OnPrepare(env types.Envelope) (*types.Envelope, logstore.EntryKey, error)`
  - `func (c *Core) OnCommit(env types.Envelope) (bool, logstore.EntryKey, error)`
  - `func (c *Core) IsCommitted(key logstore.EntryKey) bool`

### 实现清单（文件级）
- `pkg/pbft/core/core.go`
- `pkg/pbft/core/core_test.go`

### 测试清单（通过/失败原因）
- `pkg/pbft/core/core_test.go`
  - 覆盖: primary 处理 request、非 primary 拒绝、pre-prepare 校验、prepared 触发 commit、commit quorum 提交、dispatch 入口、digest 冲突拦截。
- 执行命令:
  - `GOCACHE=/Users/ben/Projects/pbft/.cache/go-build /opt/homebrew/bin/go test ./...`
- 当前结果:
  - `ok github.com/ben/pbft/pkg/pbft/core`
  - `ok github.com/ben/pbft/pkg/pbft/crypto`
  - `ok github.com/ben/pbft/pkg/pbft/logstore`
  - `ok github.com/ben/pbft/pkg/pbft/types`

### 已知限制
- `HandleClientRequest` 目前使用本地构造 `client-local` 与时间戳生成 `request_id`，后续会由客户端层传入真实请求元数据。
- 仅覆盖正常路径，不含 view-change/checkpoint/watermark。
- `core` 当前不包含执行器回调（提交后执行在后续阶段接入）。

### 风险与下一步
- 风险: 状态机动作已可测试，但尚未接入真实 transport，系统级时序问题待阶段D验证。
- 下一步: 进入阶段D，实现 transport 抽象与 in-memory 实现，将 core 动作接入事件总线。

## 下一阶段计划
进入阶段D前置条件:
- 核心状态机对外接口冻结（至少本阶段内不破坏）。
- 明确 transport 抽象中的消息载体为 `types.Envelope`。
- 增加 in-memory 广播与定向发送能力，以支撑多节点仿真测试。

## 变更记录
- 2026-03-01: 初始化阶段A代码骨架，落地 `types + crypto` 及对应测试，建立分阶段文档模板与更新规范。
- 2026-03-01: 安装 Go 1.26.0，执行 `go test ./...` 连续 3 次通过，更新阶段A状态为已完成。
- 2026-03-01: 完成阶段B `logstore`（去重、证书判定、冲突检测）并新增测试，更新阶段状态与下一阶段前置条件。
- 2026-03-01: 完成阶段C `core` 状态机（OnPrePrepare/OnPrepare/OnCommit、dispatch 入口）并新增测试，更新阶段状态与阶段D前置条件。
