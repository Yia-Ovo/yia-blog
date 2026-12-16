-- 企业角色增量：只创建所有权与审计结构，不选择所有者、不改动已有账号。
-- 执行前备份并盘点 role=0、未知角色、软删除账号；已有多个超管必须先明确归属。
-- MySQL 8.0.16+ 执行 CHECK；旧版本也由 Domain/Repo 固定 id=1 并拒绝普通所有权写入。

CREATE TABLE `system_ownership` (
  `id` TINYINT UNSIGNED NOT NULL COMMENT '唯一归属行，固定为1',
  `owner_admin_id` BIGINT UNSIGNED NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_owner_admin_id` (`owner_admin_id`),
  CONSTRAINT `chk_system_ownership_singleton` CHECK (`id` = 1),
  CONSTRAINT `fk_system_ownership_admin` FOREIGN KEY (`owner_admin_id`) REFERENCES `admin` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE `admin_role_audit` (
  `id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `operator_id` BIGINT UNSIGNED NOT NULL,
  `target_id` BIGINT UNSIGNED NOT NULL,
  `action` VARCHAR(32) NOT NULL,
  `before_role` TINYINT NOT NULL COMMENT '-1表示创建前不存在',
  `after_role` TINYINT NOT NULL,
  `before_status` TINYINT NOT NULL COMMENT '-1表示创建前不存在',
  `after_status` TINYINT NOT NULL,
  `create_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_admin_role_audit_target` (`target_id`, `id`),
  KEY `idx_admin_role_audit_operator` (`operator_id`, `id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 结构完成后，按 README 明确选定并手工绑定所有者。
-- 不自动降级旧 role=0、不自动提升其他角色，也不自动使现有 Token 失效。
