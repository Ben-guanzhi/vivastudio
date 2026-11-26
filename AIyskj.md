【任务】AI 首次发送确认（consent）+ 请求审计
【对标 DBeaver】mandatory consent 与 debug log——但这里默认不落盘
【归属里程碑】M7

【实现要点】
- 云端 provider 首次生成前**不发送任何内容**：弹窗列出去向 endpoint、会话目标、仅发送哪些引用表
- 确认后 settings 只写布尔值（不含密钥/表名），可随时撤销；本地 ollama 不询问（不出本机）
- 每次真实请求记入**内存**审计：provider/模型/目标/引用表/逐字 prompt；可查看、可复制此请求，不写磁盘

【铁律自查】
- 诚实：consent 状态如实展示，撤销立即生效
- 安全：API Key 走 OS 凭据库，绝不进 settings
- 方言：不涉及

【验证】
- 关键断言：未确认前不 arm、不记日志、不授予 consent
