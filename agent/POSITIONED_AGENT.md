# Positioned Agent

## 核心判断

对 `Matrix` 来说，agent 当前首先面对的不是“人格”，而是：

- `工位`
- `任务`

也就是说，`Matrix` 负责定义 agent 在什么位置工作、接什么合同、产出什么结果；
而 agent 的人格、表达风格、行为偏好，不应直接内嵌在 `Matrix` 里。

一句话：

`职责由 Matrix 定义，人格由 Memory 装配。`

---

## 为什么这样拆

如果把人格直接塞进 Matrix，会立刻出现几个问题：

- 治理系统开始承担人格建模，边界变脏
- Task / Seat / Workflow 会和风格、偏好、语气硬耦合
- 同一工位无法灵活切换不同人格配置
- 每加一种 agent 风格，就会推动 Matrix 扩展领域模型

而当前更稳的方向是：

- `Matrix` 只负责治理
- `Memory System` 负责人格装配
- `Agent Runtime` 负责执行

这样系统层次清楚，后续扩展也更轻。

---

## 三层分工

### 1. Matrix：定义职责与约束

`Matrix` 负责：

- 工位语义
- task 分配
- task contract
- seat 占用
- workflow 顺序
- 结构校验
- review / reject / retry / close

对 Matrix 来说，agent 是一个接 task 的执行体。

它不需要知道：

- agent 的人格细节
- 写作风格
- 表达语气
- 价值倾向
- 长期偏好

这些都不应进入治理核心。

---

### 2. Memory System：装配人格与能力

`Memory System` 负责按工位和任务装配人格配置。

它的输入不是“随便生成一个人设”，而是：

- 当前工位
- 当前任务类型
- 当前领域上下文
- 历史反馈
- 五器官定义

它的输出是一个可供执行时使用的配置包，例如：

- 语气
- 风格
- 禁忌
- 偏好
- 表达密度
- 术语使用规则
- 常用结构模板
- 质量标准

所以 Memory 不负责发任务，而负责：

`把执行体配置成适合这个工位与任务的那个人。`

---

### 3. Agent Runtime：执行被装配后的角色

`Agent Runtime` 负责：

- 获取 TaskContract
- 读取工位配置
- 向 Memory 请求人格装配
- 组合执行上下文
- 调模型 / 工具
- 产出 artifact
- 做本地验证
- 提交给 Matrix

它既不定义治理规则，也不定义人格理论；
它只是把两边拼起来并执行。

---

## 工位与人格的关系

这里最关键的点是：

`工位是稳定职责，人格是可装配层。`

例如一个 `Writer` 工位：

- 稳定的是：负责文字生产
- 不稳定的是：写得像谁、用什么语气、偏长偏短、偏理性还是偏感性

所以同一个 `Writer` 工位，可以装出不同人格版本：

- 品牌文案型 writer
- 技术写作型 writer
- SEO 长文型 writer
- 冷静分析型 writer
- 高密度摘要型 writer

它们都是同一工位的不同人格装配，不是不同治理对象。

---

## Seat 的意义

在这套理解里，`Seat` 可以被看作：

`工位在一次任务执行中的占位实例`

也就是说：

- `Position` 是抽象职责
- `Seat` 是当前被某个 agent runtime 占据的执行位

Seat 不等于人格，也不等于 agent 本身。

Seat 更像是：

- 一个任务上下文入口
- 一个占用关系
- 一个执行中的位置

所以：

- 工位描述“应该由谁来做什么”
- Seat 描述“这次是谁坐上去执行”

---

## 五器官在这里的位置

你提到“五器官定义，进行配置”，这很关键。

在这套模型里，五器官不应直接成为 Matrix 实体，而应作为：

`人格与能力装配的 schema`

也就是说，五器官不是治理对象，而是配置语言。

它们可以用来描述：

- 感知方式
- 表达方式
- 判断倾向
- 记忆偏好
- 行动风格

具体叫什么、怎么拆，可以后续再细化；
但它们的系统位置已经可以先确定：

- 不属于 Matrix 状态机
- 不属于 Task 基础模型
- 不属于 Seat 生命周期
- 属于 Memory System 输出人格配置时的结构定义

一句话：

`五器官是装配人格的语义骨架，不是治理层实体。`

---

## 推荐的数据流

如果把这套东西串起来，一次执行的正确数据流应该是：

```text
Matrix
  -> 提供 TaskContract
  -> 指定 Seat / 工位语义

Agent Runtime
  -> 读取 TaskContract
  -> 读取 Seat / Position
  -> 向 Memory System 请求配置

Memory System
  -> 基于工位 + 任务 + 五器官定义
  -> 生成 PersonaConfig

Agent Runtime
  -> 用 PersonaConfig + TaskContract 执行
  -> 产出 artifact
  -> 回交 Matrix
```

也就是：

`Task 由 Matrix 下发，Persona 由 Memory 装配，执行由 Agent Runtime 完成。`

---

## 推荐的最小对象

为了不让概念继续混淆，可以先只承认三个对象：

### 1. `TaskContract`

来自 Matrix，描述：

- 当前节点要做什么
- 输入是什么
- 输出是什么
- 限制是什么

### 2. `SeatProfile`

来自工位定义，描述：

- 当前工位名称
- 当前工位职责
- 接单范围
- 默认能力边界

### 3. `PersonaConfig`

来自 Memory System，描述：

- 风格
- 语气
- 偏好
- 结构倾向
- 禁忌
- 质量标准
- 五器官配置结果

执行时，agent 真正消费的是：

`TaskContract + SeatProfile + PersonaConfig`

而不是单独某一个。

---

## 对“写内容 agent”的直接解释

如果当前重点是内容输出较多，那么目标不应再是一个“什么都能跑的 agent”，而应是：

`Content Writer Agent`

它的构成应该是：

- 工位：`writer`
- 任务：文字生产类 task
- 人格：从 memory 拉取
- 五器官：决定表达/判断/组织方式
- 协议：通过 Matrix task protocol 接单执行

所以它的身份不是：

- `kimi-k2.5`
- `llm_worker`
- `generic executor`

而是：

- `writer`
- `content_writer`
- `article_writer`

模型只是它的底层执行引擎，不是它的岗位身份。

---

## 一句话边界

最后把边界压缩成最简单的话：

- `Matrix` 决定你坐在哪个工位、现在做什么任务
- `Memory` 决定你以什么人格和方式去做
- `Agent Runtime` 决定你怎么把这件事真正执行出来

所以当前最重要的系统判断是：

`先把 agent 定义成带工位的独立执行体，再把人格从记忆系统里装配进去。`
