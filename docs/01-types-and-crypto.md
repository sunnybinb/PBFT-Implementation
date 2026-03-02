# 阶段 A 实现详解：types + crypto

> 对应代码路径：`pkg/pbft/types/`、`pkg/pbft/crypto/`  
> 涉及测试：`pkg/pbft/types/message_test.go`、`pkg/pbft/crypto/crypto_test.go`

---

## 1. 背景与目标

PBFT（Practical Byzantine Fault Tolerance）是一个三阶段共识协议：**Pre-Prepare → Prepare → Commit**。  
在进入网络和状态机之前，需要先把两件事做扎实：

1. **消息契约**：各阶段间传递什么数据结构，如何校验，如何序列化。
2. **密码学原语**：如何对消息做摘要（哈希）、如何签名并验证来源真实性。

阶段 A 的边界非常清晰：**不涉及网络、不涉及状态机**，纯粹在内存里完成"数据 → 签名 → 验证"的闭环。

---

## 2. 目录结构

```
pkg/pbft/
├── types/
│   ├── message.go        # 消息类型与字段校验
│   ├── codec.go          # 序列化与 canonical bytes
│   └── message_test.go   # 类型层单元测试
└── crypto/
    ├── hash.go           # SHA-256 摘要
    ├── sign.go           # ed25519 签名 / 验签
    └── crypto_test.go    # 密码学单元测试
```

---

## 3. `pkg/pbft/types`：消息层

### 3.1 消息类型枚举

```go
type MessageType int

const (
    MessageTypeUnknown    MessageType = iota
    MessageTypeRequest
    MessageTypePrePrepare
    MessageTypePrepare
    MessageTypeCommit
    MessageTypeReply
)
```

共 5 类有效消息，对应 PBFT 正常路径的完整生命周期：

| 类型 | 角色 | 含义 |
|---|---|---|
| `Request` | 客户端 → 主节点 | 提交操作请求 |
| `PrePrepare` | 主节点 → 所有副本 | 为请求分配序号并广播 |
| `Prepare` | 副本 → 所有副本 | 声明接受预准备 |
| `Commit` | 副本 → 所有副本 | 声明本地准备完成 |
| `Reply` | 副本 → 客户端 | 返回执行结果 |

`MessageTypeUnknown = 0` 是零值哨兵，用于校验时快速拒绝未初始化的消息。

### 3.2 具体消息结构

每类消息有独立的 Go 结构体，携带该阶段需要的业务字段，并实现 `ValidateBasic()` 进行基础校验。

**`Request`** — 客户端请求体：

```go
type Request struct {
    ClientID  string `json:"client_id"`     // 客户端唯一标识
    RequestID string `json:"request_id"`    // 幂等 ID，防止重放
    Operation []byte `json:"operation"`     // 要执行的操作内容
    Timestamp int64  `json:"timestamp"`     // Unix 毫秒，防重放 + 排序
}
```

**`PrePrepare`** — 主节点的提案，直接嵌入原始请求，建立"序号 → 请求"的绑定：

```go
type PrePrepare struct {
    Request Request `json:"request"`
}
```

**`Prepare`** / **`Commit`** — 目前为空结构体（业务字段通过外层 `Envelope` 携带）：

```go
type Prepare struct{}
type Commit  struct{}
```

将协议元数据（`view/seq/digest`）统一放在 `Envelope` 而非具体消息体里，这是阶段 A 的核心设计决策，避免后续序列化/签名路径分叉。

### 3.3 `Envelope`：统一信封

```go
type Envelope struct {
    Type      MessageType `json:"type"`
    View      uint64      `json:"view"`
    Seq       uint64      `json:"seq"`
    Digest    []byte      `json:"digest"`
    ReplicaID uint64      `json:"replica_id"`
    Timestamp int64       `json:"timestamp"`
    Payload   []byte      `json:"payload"`
    Signature []byte      `json:"signature,omitempty"`
}
```

`Envelope` 是网络层传递的最小单位，含义如下：

| 字段 | 用途 |
|---|---|
| `Type` | 标识内层消息类型，决定路由和校验规则 |
| `View` | 当前视图号，view-change 时递增 |
| `Seq` | 全局序号，保证提交全序 |
| `Digest` | 对应 `Request` 的 SHA-256 摘要，PrePrepare/Prepare/Commit 三阶段引用相同 Digest |
| `ReplicaID` | 发送方副本 ID |
| `Timestamp` | 防重放 |
| `Payload` | 编码后的具体消息体（JSON bytes） |
| `Signature` | 对 canonical bytes 的 ed25519 签名（签名后附加） |

**`ValidateBasic()` 校验规则：**

- `Type` 必须是已知非 Unknown 类型。
- `Timestamp > 0`（拦截零值哨兵）。
- `PrePrepare/Prepare/Commit`：`Seq > 0` 且 `Digest` 非空。
- `Request/PrePrepare/Reply`：`Payload` 非空。

这些规则在消息进入状态机前完成前置校验，避免 nil/零值污染状态机逻辑。

### 3.4 `codec.go`：序列化与 Canonical Bytes

**普通序列化**（用于 Payload 字段）：

```go
func MarshalMessage(v any) ([]byte, error)
func UnmarshalMessage(data []byte, out any) error
```

阶段 A 使用 JSON，理由：
- 零额外依赖，标准库即可。
- 可读性强，便于早期调试。
- protobuf/msgpack 的序列化性能优势在阶段 A 不是瓶颈，后续阶段按需替换。

**Canonical Bytes**（用于签名）：

```go
func CanonicalBytes(env Envelope) ([]byte, error)
```

签名不能包含 `Signature` 字段本身（否则循环依赖），因此定义 `canonicalEnvelope` 中间类型，仅保留需要签名保护的核心字段：

```go
type canonicalEnvelope struct {
    Type      MessageType
    View      uint64
    Seq       uint64
    Digest    []byte
    ReplicaID uint64
    Timestamp int64
    Payload   []byte
}
```

**关键性质**：同一 `Envelope` 无论 `Signature` 字段取何值，`CanonicalBytes()` 的输出完全相同，签名结果也完全相同。测试 `TestCanonicalBytesIgnoresSignature` 和 `TestCanonicalSignedBytesStable` 验证了这一不变式。

---

## 4. `pkg/pbft/crypto`：密码学层

### 4.1 `hash.go`：SHA-256 摘要

```go
func Hash(data []byte) [32]byte {
    return sha256.Sum256(data)
}
```

封装标准库，返回固定长度数组。用途：
- 计算 `Request` 的摘要，填入 `Envelope.Digest`。
- 三阶段消息通过 `Digest` 引用同一请求，而无需携带完整 Payload。

### 4.2 `sign.go`：ed25519 签名

```go
func GenerateKeyPair() (pub ed25519.PublicKey, priv ed25519.PrivateKey, err error)
func Sign(priv ed25519.PrivateKey, data []byte) ([]byte, error)
func Verify(pub ed25519.PublicKey, data []byte, sig []byte) bool
```

选择 ed25519 的理由：
- 标准库原生支持（`crypto/ed25519`），无第三方依赖。
- 签名固定 64 字节，验签时间快。
- 密钥短（公钥 32 字节），便于放入消息头。

`Sign` / `Verify` 是对 raw bytes 的底层操作，供上层包装。

### 4.3 Envelope 签名入口

```go
func SignEnvelope(priv ed25519.PrivateKey, env types.Envelope) ([]byte, error)
func VerifyEnvelope(pub ed25519.PublicKey, env types.Envelope) (bool, error)
```

这是业务侧唯一需要调用的签名接口，流程如下：

```
SignEnvelope:
  CanonicalBytes(env) → raw bytes → ed25519.Sign(priv, raw) → sig

VerifyEnvelope:
  CanonicalBytes(env) → raw bytes → ed25519.Verify(pub, raw, env.Signature)
```

`VerifyEnvelope` 在 `env.Signature` 为空时直接返回错误，而非 `false`，便于调用方区分"签名校验失败"与"消息未签名"两种语义。

---

## 5. 签名全流程示例

以一个 Prepare 消息为例，完整的签名→传输→验证路径如下：

```
1. 副本 3 构造 Envelope:
   env := types.Envelope{
       Type: MessageTypePrepare, View: 1, Seq: 2,
       Digest: hash(request), ReplicaID: 3,
       Timestamp: now(), Payload: marshalMessage(Prepare{}),
   }

2. 签名:
   sig, _ := crypto.SignEnvelope(priv, env)
   env.Signature = sig

3. 序列化发送:
   wire, _ := types.MarshalMessage(env)
   transport.Broadcast(wire)

4. 接收端反序列化:
   var recv types.Envelope
   types.UnmarshalMessage(wire, &recv)

5. 校验签名:
   ok, _ := crypto.VerifyEnvelope(pub[sender], recv)
   if !ok { drop message }

6. 基础字段校验:
   if err := recv.ValidateBasic(); err != nil { drop message }
```

---

## 6. 测试覆盖

### `pkg/pbft/types/message_test.go`

| 测试名 | 验证内容 |
|---|---|
| `TestMarshalUnmarshalRequestRoundTrip` | Request JSON 序列化往返一致 |
| `TestMarshalUnmarshalPrePrepareRoundTrip` | PrePrepare 嵌套 Request 序列化一致 |
| `TestMarshalUnmarshalPrepareRoundTrip` | 空结构体 Prepare 序列化往返 |
| `TestMarshalUnmarshalCommitRoundTrip` | 空结构体 Commit 序列化往返 |
| `TestMarshalUnmarshalReplyRoundTrip` | Reply 序列化往返一致 |
| `TestEnvelopeValidateBasicRejectsMissingRequiredFields` | 枚举 5 种非法 Envelope，每种都应返回错误 |
| `TestCanonicalBytesIgnoresSignature` | 不同 Signature 值，CanonicalBytes 输出相同 |

### `pkg/pbft/crypto/crypto_test.go`

| 测试名 | 验证内容 |
|---|---|
| `TestHashDeterministic` | 相同输入 Hash 输出相同 |
| `TestSignVerifyRawBytes` | 正确签名后 Verify 通过 |
| `TestVerifyFailsOnPayloadTamper` | 篡改消息内容后 Verify 失败 |
| `TestVerifyFailsWithWrongPublicKey` | 使用错误公钥 Verify 失败 |
| `TestEnvelopeSignatureRoundTrip` | SignEnvelope + VerifyEnvelope 往返成功 |
| `TestEnvelopeSignatureFailsAfterCoreFieldMutation` | 签名后修改 Seq，VerifyEnvelope 返回 false |
| `TestSignRejectsInvalidPrivateKey` | 无效私钥 Sign 返回错误 |
| `TestVerifyEnvelopeRequiresSignature` | 无 Signature 字段时 VerifyEnvelope 返回错误 |
| `TestCanonicalSignedBytesStable` | 忽略 Signature 后两次 SignEnvelope 产生相同签名 |

运行：
```bash
go test ./pkg/pbft/types/... ./pkg/pbft/crypto/...
```

---

## 7. 设计约束与后续影响

| 决策 | 后续影响 |
|---|---|
| JSON 序列化 | 阶段 F（gRPC）可按需替换为 protobuf，不影响 `types` API |
| `Envelope` 统一信封 | `logstore`（阶段 B）和 `core`（阶段 C）直接使用 `Envelope`，无需适配层 |
| `CanonicalBytes` 排除 `Signature` | 签名验证逻辑在各阶段通用，无需为每类消息单独实现 |
| `ValidateBasic` 前置校验 | `core` 状态机可假设进入的 `Envelope` 已通过基础校验，减少防御性分支 |
| ed25519 静态密钥 | 阶段 A 不引入证书/PKI，密钥管理留给后续 `configs` 阶段 |

---

## 8. 已知局限

- **无 ViewChange/NewView/Checkpoint 消息类型**：后续 view-change 阶段需扩展 `MessageType`。
- **无 protobuf 层**：gRPC 传输（阶段 F）接入时需添加，不影响现有接口。
- **密钥管理简化**：目前仅测试阶段使用 `GenerateKeyPair()`，生产环境需从配置文件载入密钥对。
- **`Prepare`/`Commit` 体为空**：三阶段状态转移所需的元数据（view/seq/digest）均通过 `Envelope` 携带，消息体本身暂无扩展字段，后续如有需要可直接添加。
