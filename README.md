# 安全事件摘要的规范顺序与防删减核验

题面见 `task/PROMPT.txt`。本仓库实现一个 **Windows Go 只读验证工具**：给定一条完整
合法历史（含工位/角色/批次等内部记录）和一份只披露动作类型的公开回执，判断公开序列
是否确实是某条完整合法历史在“保留必要事件 + 合法等价交换 + 合成记录压缩”之后的等价
表示。工具不修改任何输入文件。

## 形式化模型

- **事件（Event）**：完整历史的一条记录，含 `action`（回执唯一允许披露的标签）、
  `role`、`station`、`batch`、`synthetic`（合成记录）、`anchor`（锚点标记）。
- **锚点（anchor）**：指出受保护状态变化的事件。锚点把规范顺序切成若干段，锚点本身
  是单例段。等价交换只能在同一段内发生，任何把事件从锚点一侧移到另一侧的交换都是
  “跨越锚点”，拒绝。
- **既定顺序（fixed）**：事件索引对 `[before, after]`，构成段内偏序（DAG）。段内公开
  顺序必须是该偏序的某个拓扑序；反向跨段边直接判历史非法。
- **可删动作（droppable）+ 局部保留规则（localRules）**：默认可省略的动作类，可被
  某批次上的 `required` 局部规则重新强制保留。锚点动作永不可删。
- **合成记录压缩（synthetic）**：同批次、同动作、连续保留的合成记录只产生一个回执
  token；被删记录会打断压缩链。
- **批次计划（batchPlan）**：计划为 0 的批次是“有计划的空批次”，出现任何事件即历史
  非法；非零计划必须与实际计数完全一致。

## 反例分类（最短前缀）

| reason | 含义 |
| --- | --- |
| `deleted_action` | 必要动作类被删掉（含锚点 token 彻底缺失），`action` 点名被删类别 |
| `anchor_crossed` | 后续段事件或锚点 token 提前出现，等价交换跨越了受保护状态变化点 |
| `extra_published` | 必要 token 全部落位但回执还有多余尾部——前缀合法不能证明完整 |
| `history_illegal` | 完整历史自身非法（fixed 反向跨锚点、环、空批次被写入、计划数不符） |

每个反例都带 `prefix`（公开序列的最短失败前缀）与定位信息（`anchorEvent` 等）。

## 独立小模型穷举（双重枚举互验）

`oracle.go` 用两套结构不同的枚举器在小模型上互相校验，并与主 `Verify` 差分测试：

1. **拓扑序枚举**：各锚点段独立做 Kahn 式 DFS，枚举全部锚点受限拓扑序；
2. **合法等价交换 BFS**：从规范顺序出发，只允许段内、非锚点、不违反 fixed 传递闭包的
   相邻交换，BFS 求可达序集合——两者必须相等（线性扩展由相邻交换连通）；
3. 对每个拓扑序枚举可删事件的全部子集并做合成压缩，得到全部合法回执集合；再对动作
   字母表上长度 0..n 的 **每个** 字符串调用 `Verify`，合法性必须与集合成员关系一致。

## 规定场景（`testdata/scenarios.json`）

- 连续两次重试：两次 `retry` 都必留，删掉一次 → `deleted_action` 且点名 `retry`；
- 同标签异角色：两个 `quarantine` 角色不同，标签可重复披露，但任一记录跨过锚点 →
  `anchor_crossed`；
- 前缀不能证明完整：合法前缀后多一个 token → `extra_published`；
- 有计划的空批次：空批次合法，向其写入事件 → `history_illegal`；
- 另有合成记录压缩、原 `fixture.json` 的 reference/boundary 用例。

## 大夹具实验（实测锚点数）

`experiment.go` 确定性生成 131 个事件、21 个锚点、含两个计划空批次的大夹具，然后
**翻转一个局部保留规则**：基线策略允许 `monitored` 在所有批次被压缩删除，严格策略用
`localRules` 把 `B00` 批次的 `monitored` 改回必留。实测：

- 回执 token 数 49 → 50（规则翻转的可观测效应）；
- **重新确认的锚点数 = 21/21，`anchorCountChanged=false`**——纯保留规则翻转不扰动任何
  锚点屏障；
- 另对严格回执做一次锚点移位篡改，工具以最短前缀 `anchor_crossed` 拒绝。

## CLI（只读）

```powershell
go test ./...
go run ./cmd/receiptverify verify fixture.json          # 失败用例退出码 3
go run ./cmd/receiptverify verify testdata/scenarios.json
go run ./cmd/receiptverify oracle testdata/scenarios.json
go run ./cmd/receiptverify experiment                   # 大夹具实测
go build -o bin/receiptverify.exe ./cmd/receiptverify
```

输入兼容最小形态（`actions`/`projection`/`fixed`，含 `fixture.json` 的 `input` 包裹）
与扩展形态（类型化 `events`/`policy`/`public`），并容忍 Windows 编辑器常见的 UTF-8 BOM。
