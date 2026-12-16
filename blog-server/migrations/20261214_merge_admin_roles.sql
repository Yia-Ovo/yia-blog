-- 将未软删除且状态正常的旧角色2/3合并为普通管理员1。
-- 使用新的空闲MySQL连接，先备份、暂停管理员写入并盘点目标账号。
-- 仅维护已明确核验的系统所有者；不自动选择所有者、不改0或未知角色。
-- 默认owner=NULL、commit=0：缺失owner拒绝执行，有效owner只做回滚演练。
-- 对照返回的候选清单和审计/更新数量后，才将commit显式改成1重新执行。
-- 依赖20261214_add_admin_roles.sql的归属/审计结构；不通过应用自动执行。

DROP PROCEDURE IF EXISTS yia_merge_admin_roles_20261214;
DELIMITER $$
CREATE PROCEDURE yia_merge_admin_roles_20261214(
    IN p_confirmed_owner_id BIGINT UNSIGNED,
    IN p_commit TINYINT
)
BEGIN
    DECLARE v_owner_id BIGINT UNSIGNED DEFAULT 0;
    DECLARE v_operator_id BIGINT UNSIGNED DEFAULT 0;
    DECLARE v_expected BIGINT UNSIGNED DEFAULT 0;
    DECLARE v_audited BIGINT DEFAULT 0;
    DECLARE v_updated BIGINT DEFAULT 0;
    DECLARE v_started BOOLEAN DEFAULT FALSE;

    DECLARE EXIT HANDLER FOR NOT FOUND
    BEGIN
        IF v_started THEN ROLLBACK; END IF;
        DROP TEMPORARY TABLE IF EXISTS yia_admin_merge_snapshot;
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Owner identity or ownership row is missing';
    END;
    DECLARE EXIT HANDLER FOR SQLEXCEPTION
    BEGIN
        IF v_started THEN ROLLBACK; END IF;
        DROP TEMPORARY TABLE IF EXISTS yia_admin_merge_snapshot;
        RESIGNAL;
    END;

    IF p_confirmed_owner_id IS NULL OR p_confirmed_owner_id = 0 THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'An explicitly confirmed owner ID is required';
    END IF;
    IF p_commit IS NULL OR p_commit NOT IN (0, 1) THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Commit flag must be 0 or 1';
    END IF;
    IF @@session.autocommit <> 1 THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Use a new idle connection with autocommit enabled';
    END IF;

    DROP TEMPORARY TABLE IF EXISTS yia_admin_merge_snapshot;
    CREATE TEMPORARY TABLE yia_admin_merge_snapshot (
        id BIGINT UNSIGNED NOT NULL PRIMARY KEY,
        before_role TINYINT NOT NULL,
        before_status TINYINT NOT NULL,
        before_token_version BIGINT UNSIGNED NOT NULL
    ) ENGINE=InnoDB;

    START TRANSACTION;
    SET v_started = TRUE;

    -- 与应用事务保持相同锁顺序：唯一归属行 -> 操作者 -> 目标。
    SELECT owner_admin_id INTO v_owner_id
    FROM system_ownership WHERE id = 1 FOR UPDATE;
    IF v_owner_id <> p_confirmed_owner_id THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Confirmed owner does not match system ownership';
    END IF;
    SELECT id INTO v_operator_id FROM `admin`
    WHERE id = v_owner_id AND `role` = 0 AND status = 1 AND deleted_at IS NULL
    FOR UPDATE;

    SELECT id, `role`, status, token_version FROM `admin`
    WHERE `role` IN (2, 3) AND status IN (0, 1) AND deleted_at IS NULL
    ORDER BY id FOR UPDATE;
    INSERT INTO yia_admin_merge_snapshot (id, before_role, before_status, before_token_version)
    SELECT id, `role`, status, token_version FROM `admin`
    WHERE `role` IN (2, 3) AND status IN (0, 1) AND deleted_at IS NULL;
    SELECT COUNT(*) INTO v_expected FROM yia_admin_merge_snapshot;

    INSERT INTO admin_role_audit
        (operator_id, target_id, action, before_role, after_role, before_status, after_status, create_at)
    SELECT v_operator_id, id, 'admin.role.merge', before_role, 1, before_status, before_status, NOW()
    FROM yia_admin_merge_snapshot ORDER BY id;
    SET v_audited = ROW_COUNT();
    IF v_audited <> v_expected THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Role merge audit count does not match the snapshot';
    END IF;

    -- 只改角色和令牌版本，保留状态、删除标记、文章作者及其它账号资料。
    UPDATE `admin` AS a
    JOIN yia_admin_merge_snapshot AS s ON a.id = s.id
    SET a.`role` = 1, a.token_version = a.token_version + 1, a.update_at = NOW()
    WHERE a.`role` = s.before_role
      AND a.status = s.before_status
      AND a.token_version = s.before_token_version
      AND a.deleted_at IS NULL;
    SET v_updated = ROW_COUNT();
    IF v_updated <> v_expected THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Role merge update count does not match the snapshot';
    END IF;

    SELECT id, before_role, 1 AS after_role, before_status AS preserved_status,
           before_token_version, before_token_version + 1 AS after_token_version
    FROM yia_admin_merge_snapshot ORDER BY id;
    DROP TEMPORARY TABLE yia_admin_merge_snapshot;
    IF p_commit = 1 THEN
        COMMIT;
    ELSE
        ROLLBACK;
    END IF;
    SET v_started = FALSE;
    SELECT p_commit AS committed, v_expected AS candidate_rows,
           v_audited AS audit_rows, v_updated AS updated_rows;
END$$
DELIMITER ;

SET @yia_merge_confirmed_owner_id = NULL;
SET @yia_merge_commit = 0;
CALL yia_merge_admin_roles_20261214(@yia_merge_confirmed_owner_id, @yia_merge_commit);
DROP PROCEDURE yia_merge_admin_roles_20261214;