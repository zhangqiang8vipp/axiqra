# 国密端到端加密（SM2 + SM4）协议与 MCP/CLI 手册

## 1. 混合信封加密模型（`SM2-SM4-CTR-SM3`）

| 层级 | 算法 | 作用与特性 |
| :--- | :--- | :--- |
| 内容加密（对称） | SM4-CTR + HMAC-SM3 | 每次写入生成随机 128-bit DEK 与随机 IV，加密正文、摘要、标签或行内密文块，并附认证码防篡改 |
| 密钥封装（非对称） | SM2 椭圆曲线公钥密码 | 用接收方 SM2 公钥（`04` 开头 130 位 hex）封装一次性 DEK 为 `recipients[].wrap`；解密必须持有对应 64 位 SM2 私钥 |
| 口令保护（派生 + 对称） | PBKDF2-HMAC-SM3（120,000 轮）+ SM4-CTR-HMAC-SM3 | 包装导出备份 `.axiqra-key.json` 中的 SM2 私钥（口令 ≥ 8 位）；独立口令块必须嵌套在 SM2 外层信封内（`SM2(SM4_PIN(明文))`） |
| 盲索引与向量检索 | HMAC-SM3 盲词元 + 保内积正交向量变换 | 关键词转换为 `bt_<16位hex>` 盲词元；向量经由私钥派生的正交变换打乱坐标但保持余弦相似度 `<Qu, Qv> = <u, v>`，服务端不存明文也能执行混合检索 |

## 2. 服务端获取密钥的 4 种来源（按优先级）

1. **工具单次入参**：调用 MCP 工具时直接传 `private_key`（解密/建索引）或 `public_key`（仅加密写入，零知识，私钥不出本机）。
2. **HTTP 请求头 / CLI 参数**：`X-Axiqra-E2EE-Key: <64位hex私钥>` 或 `-e2ee-key <64位hex私钥>`。
3. **本机环境变量**：`AXIQRA_E2EE_PRIVATE_KEY`（适合本机 `stdio` MCP / CLI）。
4. **临时内存租约（`ram_lease`）**：通过 `POST /api/v1/e2ee/mcp-unlock` 授权指定分钟数的临时解密租约（私钥仅驻留后端内存，到期自动擦除）；`DELETE /api/v1/e2ee/mcp-unlock` 立即撤销并擦除。

```powershell
# Windows 本机环境变量示例（重启 MCP 客户端或新开终端后生效）
setx AXIQRA_E2EE_PRIVATE_KEY "<64位十六进制SM2私钥>"
```

## 3. MCP 工具参数速查

| 工具 | 关键参数 | 行为说明 |
| :--- | :--- | :--- |
| `knowledge_search` | `query`, `tier`, `top_k`, `private_key?` | 提供私钥来源时，自动把查询转为盲词元 + 正交向量并解密命中片段；私钥查询**不写入** `rag_query_logs` |
| `context_pack` | `query`, `space_id`, `token_budget`, `format`, `private_key?` | 携带私钥时可将私密文档纳入上下文打包 |
| `document_get` | `document_id`, `mode`, `reveal_vaults?`, `private_key?` | 读取整篇 E2EE 文档时自动解密；明文文档内嵌 `xyv1:...` 或 `axiqra-vault` 块时，有私钥默认展开（`reveal_vaults=false` 保持脱敏） |
| `document_create` | `space_id`, `title`, `content_markdown`, `encrypt=true`, `mask_title?`, `public_key?`, `private_key?` | 只传 `encrypt=true` 也会自动查找已登记的激活 SM2 公钥做零知识加密；同时提供私钥时一并生成盲索引 |
| `document_update` | `document_id`, `base_version`, `content_markdown`, `encrypt?`, `mask_title?`, `public_key?`, `private_key?` | 默认保持原加密状态；传 `encrypt=true` 升级为私密，传 `encrypt=false` 降级为明文 |

## 4. REST 接口分组（`/api/v1/e2ee/*`）

- 密钥列表、登记公钥、状态更新、吊销与批量轮换
- 密文分片与盲向量写入 / 检索：`e2ee/chunks`、`e2ee/embed`、`e2ee/search`
- 清除服务端历史明文版本：`purge-plaintext`
- 临时内存解密租约：`GET/POST/DELETE /api/v1/e2ee/mcp-unlock`

## 5. 无默认密钥与泄露应急

- 服务端**没有任何内置或共享默认密钥**；若 64 位 SM2 私钥与 `.axiqra-key.json` 备份同时丢失，平台在数学上无法找回历史密文。
- 怀疑私钥泄露时的标准处置顺序：
  1. 若仍持有旧私钥：生成新 SM2 密钥对，解开全部密文后用新公钥重封装、刷新盲索引、调用 `purge-plaintext` 清空旧历史版本；
  2. 将旧密钥标记为 `revoked`，并调用 `DELETE /api/v1/e2ee/mcp-unlock` 擦除云端内存租约；
  3. 同步更新本机 `AXIQRA_E2EE_PRIVATE_KEY` 等客户端凭据。
