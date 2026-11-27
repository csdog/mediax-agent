# 发布与排期

- `article` 需要标题和正文，最多一张封面；`image` 需要正文且附件只能是图片；`video` / `audio` 各需一个对应文件。
- `task_create` 直接接收结构化参数，素材为本机绝对路径；Desktop 校验账号、身份、内容与素材并保存任务快照。
- 定时使用包含时区的 ISO 时间；仅可通过 `task_reschedule` 更改全部目标仍为 `scheduled` 的任务。
- `calendar_list` 的时间范围含开始、不含结束；日期边界按用户时区换算。
- 任务操作使用 task ID；`target_retry` / `target_resume` / `target_verify` 使用目标 ID。
- `pending` / `running` 表示等待或执行中，`scheduled` 表示等待到点，均不表示发布成功。
- `awaiting_user` 需要用户在 Desktop 完成登录、验证码或身份处理。
- `submitted` / `unknown` 可能已经发出，只核验，不重新提交；`verified` 为已核验成功。
- 创建请求超时后先查询记录；当前接口没有幂等键，重复调用可能重复发布。
