## Context

现有 GET /api/sessions/{id}/code/context 支持 workspace、artifacts 和 filesystem。internal/codeview/service.go 的 bindFilesystem 已把会话绑定到只读主机根。web/src/domains/code/code-reveal.ts 用它打开外部路径。
internal/codeview/navigation.go 的 Tree 和 Search 共用 Browse 检查，Search 从绑定根递归；仅打开 Browse 会意外允许全盘搜索。

## Goals / Non-Goals

目标是在 Linux/macOS 上找到并预览服务账户可访问的文件。全盘搜索、修改外部文件、追踪 agent 写入历史和改变 PTY 工作目录均在本次范围之外。

## Decisions

1. 复用会话的 filesystem context 与节点标识。增加会话级只读目录定位接口，接受互斥的 location（home、temp）或 absolutePath。请求携带 contextId，返回现有 CodeLocation（根相对路径、nodeId 和类型）。
   前端据此显示绝对路径并计算上级目录。随后使用已有 tree 分页与文件读取流程。避免为每个输入路径创建长期绑定。旧客户端可继续使用已有入口。
2. 快捷位置由 Go 服务通过 os.UserHomeDir 和 os.TempDir 解析并验证。快捷目录可能是符号链接（如 macOS 的临时路径），定位时解析为实际目标；沿用描述符打开与节点校验，最终确认目标是可列举目录。禁止把输入拼入 shell。普通文件预览沿用类型及大小限制，目录链接通过显式定位进入，避免递归跟随。
3. 对 filesystem 单独允许按节点列举，服务端显式拒绝该上下文的递归搜索、变更和上传。复核所有消费 Browse 的入口。保留单目录条目上限、200 项分页、超时和取消。快捷入口与手动定位共享逻辑，即使目标落在工作区内，主机模式也只读。
4. 导航区放置主目录、临时目录、工作区入口和可编辑路径。窄屏保留两个有可访问名称的快捷按钮，长路径可横向滚动。新会话默认工作区。导航成功后才替换路径和列表；请求按会话与导航序号提交，丢弃过时响应。切换后清理树选择、分页和展开缓存，保留原有文档标签的来源与未保存状态。
5. 路径不存在、不是目录、权限不足时展示目标路径及对应原因，允许修改后重试。列举后文件被清理时，阅读器提示文件已消失，允许刷新当前目录。

## Risks / Trade-offs

服务账户可读的隐藏文件也可能出现在列表中。沿用现有鉴权与会话生命周期，拒绝设备、管道等特殊节点的内容预览。HOME/TMPDIR 以服务进程环境为准；启动脚本单独覆盖 agent 环境时，用户可输入 agent 报告的绝对路径。

## Migration Plan

先增加兼容的服务能力和契约，再接入文件面板。回退时移除主机导航入口并恢复 filesystem 的列举限制；已有终端外部文件引用继续使用原读取路径。
