# PBFT 目录化实现顺序与测试流程（基于 `cmd/pkg/examples/configs`）

## Summary
按“先核心正确性、再网络接入、最后鲁棒性”的顺序推进。  
每个阶段都配套测试门禁，保证后续阶段不在不稳定基础上叠加复杂度。

## 目录与职责
1. `/Users/ben/Projects/pbft/cmd/pbft-node/main.go`
- 单节点进程入口，读取配置并启动 `pkg/pbft/node`。

2. `/Users/ben/Projects/pbft/pkg/pbft/types/`
- PBFT 消息、枚举、序列化结构（`Request/PrePrepare/Prepare/Commit/Reply`）。

3. `/Users/ben/Projects/pbft/pkg/pbft/crypto/`
- `sha256` 摘要、`ed25519` 签名验签。

4. `/Users/ben/Projects/pbft/pkg/pbft/logstore/`
- 按 `(view, seq, digest)` 聚合消息，去重与证书判定。

5. `/Users/ben/Projects/pbft/pkg/pbft/core/`
- 三阶段状态机、prepared/committed 判定、提交触发。

6. `/Users/ben/Projects/pbft/pkg/pbft/transport/`
- `interface` 抽象 + `inmem` 实现 + `grpc` 实现。

7. `/Users/ben/Projects/pbft/pkg/pbft/node/`
- 节点生命周期、消息收发编排、超时调度器挂载点。

8. `/Users/ben/Projects/pbft/examples/local-cluster/`
- 本地多节点演示（4 节点）和客户端压测入口。

9. `/Users/ben/Projects/pbft/configs/`
- 节点配置、peer 列表、超时参数。

## 实现顺序（按阶段）
1. **阶段 A：类型与密码学基础**
- 完成 `types`、`crypto`。
- 输出：消息签名闭环，digest 一致性。

2. **阶段 B：日志与证书判定**
- 完成 `logstore` 的去重、计票、`prepared/committed_local`。
- 输出：不依赖网络即可验证 quorum 逻辑。

3. **阶段 C：核心状态机**
- 完成 `core` 的 `OnRequest/OnPrePrepare/OnPrepare/OnCommit`。
- 输出：用内存事件驱动跑通正常路径。

4. **阶段 D：传输层抽象 + inmem**
- 先做 `transport` 接口和 `inmem` 实现。
- 输出：单进程多节点仿真稳定运行。

5. **阶段 E：node 编排**
- `node` 串接 `core + logstore + transport`，加最小超时框架。
- 输出：节点作为独立组件可启动和停止。

6. **阶段 F：grpc 传输**
- 增加 `transport/grpc`，不改 `core`。
- 输出：多进程节点互通。

7. **阶段 G：可运行入口与演示**
- 完成 `cmd/pbft-node`、`examples/local-cluster`、`configs`。
- 输出：一键启动 4 节点并提交请求。

8. **阶段 H：最小 View Change 骨架**
- 加超时触发与 view 切换框架（先不做完整 checkpoint 证据）。
- 输出：主节点失效时进入新 view 流程。

## 测试流程（门禁式）
1. **单元测试（阶段 A-C 必过）**
- `types`：序列化/反序列化一致。
- `crypto`：签名通过与伪造失败。
- `logstore`：重复消息去重、quorum 计票正确。
- `core`：状态转移正确，非法顺序消息被拒绝。

2. **组件测试（阶段 D-E 必过）**
- inmem 4 节点，100 请求顺序提交。
- 断言所有节点最终状态哈希一致。
- 注入重复/乱序消息，不重复执行。

3. **集成测试（阶段 F-G 必过）**
- grpc 多进程启动，客户端端到端提交成功。
- 节点重启后继续参与（简化恢复）。

4. **故障测试（阶段 H 必过）**
- 主节点停摆触发超时，进入新 view。
- 延迟/丢包场景下不出现冲突提交（安全性优先）。

5. **验收标准**
- 4 节点（`f=1`）稳定运行。
- 正常路径提交成功率 100%（测试场景内）。
- 无双花/分叉提交；重复消息不导致重复执行。

## 公共接口（先固定，减少返工）
1. `core`
- `HandleClientRequest([]byte) error`
- `HandleConsensusMessage(msg types.Message) error`

2. `transport`
- `Broadcast(msg types.Message) error`
- `Send(to uint64, msg types.Message) error`
- `RegisterHandler(func(types.Message))`

3. `node`
- `Start() error`
- `Stop() error`
- `Submit(req []byte) ([]byte, error)`

## Assumptions
1. 第一版目标是“基础 PBFT 可运行”，性能优化后置。
2. 默认参数：`n=4, f=1, ed25519, sha256, batch=1`。
3. 先完成正常路径和 view-change 骨架，再补 checkpoint/WAL/完整恢复。
