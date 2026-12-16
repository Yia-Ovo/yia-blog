# 数据库结构脚本

此目录只保存应用运行所需的建表/迁移 SQL，不包含真实数据、密码或个人笔记。数据库手动维护，不使用 GORM AutoMigrate。

新建空库执行 `20260913_initial_schema.sql`，再执行 `20261214_add_admin_roles.sql`；旧基线包含此前增量，但不包含企业角色结构。已有数据库先备份，核对实际表结构和已应用变更，再执行尚未应用的增量；不能按文件列表全部重跑。`category_schema.sql` 是分类表的独立历史脚本，完整初始化后不重复执行。

历史点赞切换使用 `20260908_add_comment_like.sql` 创建关系表。若旧系统存在 Redis Bitmap 点赞数据，应先暂停点赞/撤回写入并备份 MySQL 和 Bitmap，再核实用户/评论有效性，迁移关系到 comment_like；回填只增加关系，不再次增加聚合计数。旧写入和回填不能并发，新代码接管前检查关系数与评论计数。没有历史点赞的新空库无需此回填。

执行前确认目标数据库名和环境。测试通过不代表目标数据库已迁移；不兼容的数据变更不能仅靠回退代码恢复。

## 企业角色与系统所有者

当前固定角色：0 系统所有者（界面显示超级管理员）、1 普通管理员。普通管理员统一管理全部文章、评论、分类和普通用户；管理员账号创建、启停、重置密码及审计仅系统所有者可用。普通创建和角色接口只接受显式角色1，旧2/3和未知角色在迁移前拒绝登录及授权。管理员角色、启停、重置密码与创建和成功审计在同一事务提交，审计失败时账号变更回滚。

`system_ownership` 仅使用主键 1 的归属行，指定唯一所有者。新增结构不自动选定 ID，也不降级旧超管。绑定缺失、数据库错误、role=0 与归属不一致时，该 role=0 账号的授权及登录拒绝。上线前暂停管理员写操作，备份数据库，并用下列只读盘点核实角色与归属；不得把测试夹具账号当成真实账号。

```sql
SELECT id, admin_name, role, status, deleted_at
FROM admin ORDER BY id;
SELECT id, owner_admin_id FROM system_ownership;
```

空库先通过既有离线 bootstrap 工具创建首位 role=0，再盘点并明确绑定。已有库若有多个 role=0，应由站点所有者明确选定一个；其他旧超管在完成显式角色处置前保留数据，但不能以 role=0 获得所有者权限。未知角色拒绝授权，需要另行明确调整，脚本不自动映射。新账号 default role=1 保持历史结构，创建用例始终显式写入普通管理员角色1。

确认真实 ID 后，在维护窗口中手工执行以下绑定模板（`NULL` 必须替换为明确确认的 ID；未替换不会写入）。仅允许绑定启用且未软删除的 role=0，已存在归属时不覆盖。插入影响行数必须恰为 1，并重新读取确认；0 行或任何错误须停止发布。不同所有者的重新绑定、角色调整及旧 Token 撤销属于单独运维操作，不由本模板自动完成。

```sql
SET @yia_selected_owner_id = NULL;
START TRANSACTION;
SELECT id FROM admin
WHERE id = @yia_selected_owner_id AND role = 0 AND status = 1 AND deleted_at IS NULL
FOR UPDATE;
INSERT INTO system_ownership (id, owner_admin_id)
SELECT 1, id FROM admin
WHERE id = @yia_selected_owner_id AND role = 0 AND status = 1 AND deleted_at IS NULL;
SELECT ROW_COUNT() AS ownership_inserted_rows;
SELECT id, owner_admin_id FROM system_ownership WHERE id = 1;
-- 核对满足条件且 ownership_inserted_rows=1 后执行 COMMIT，否则 ROLLBACK。
```

本仓库不自动执行迁移或绑定。角色表单不提供网页所有权转移，自定义角色、多租户、审批流不在当前范围内。

## 合并旧的管理员角色

运营管理员、内容编辑和评论审核已合并为普通管理员。已有role=1无需改动；旧role=2/3必须通过显式数据迁移成为1，再使用新版代码登录。代码不会在读取旧值时自动扩大权限。普通用户与管理员仍是两套账号；这次迁移不改文章作者归属。

手工迁移脚本为[20261214_merge_admin_roles.sql](20261214_merge_admin_roles.sql)，依赖已创建的system_ownership和admin_role_audit。先备份并暂停管理员写入，核对唯一所有者及目标账号，使用新的空闲MySQL连接执行；需要创建/删除该辅助存储过程的权限。默认所有者ID为NULL、提交参数为0：未填写真实确认ID时拒绝账号变更，填写后也只回滚演练。脚本不猜ID、不降级旧超管、不处理未知角色、异常状态或软删除账号；这些数据需独立盘点和处置。

过程先锁归属、启用且未删除的所有者，再锁未删除且状态为0/1的旧2/3账号。以锁内快照记录原角色、状态和token_version，在同一事务插入admin.role.merge审计并将role改1、token_version加1；审计失败、条件更新或数量不符均回滚。状态保持原值，禁用账号不会被启用，所有者与未知账号不改动。

核对回滚演练返回的完整候选清单和candidate_rows/audit_rows/updated_rows，三者必须一致；确认后才将提交参数显式改成1重新执行，并再次读取角色、状态、令牌版本与审计。迁移后旧JWT因为token_version变化失效，管理员需要重新登录。重复成功迁移不会重新处理已合并为1的账号。任意错误均停止发布，不使用MySQL客户端的force继续模式；错误后可能留下同名辅助过程，只在确认本脚本创建后清理。SQL与锁行为需要真实MySQL验收，本机Go回归不代替这一项。

新空库没有旧2/3账号，无需执行合并数据脚本。原20261214_add_admin_roles.sql保留为结构迁移历史，不把本次合并加入应用启动或自动迁移。