-- 数据库角色拆分，见决策 0014。由集群管理员（超级用户或具备 CREATEROLE 的数据库属主）在目标库执行，
-- 可重复执行：首次部署在迁移之前运行，之后每次迁移后再运行一次以收紧新增对象。
-- 不含密码：登录角色的密码由部署脚本单独设置，不进入版本库。
--
-- dtros_owner   NOLOGIN，拥有 public 模式及其中全部对象，只经迁移角色使用。
-- dtros_migrate LOGIN，登录即切换为 dtros_owner，只用于 Goose 与 River 迁移。
-- dtros_app     NOLOGIN，运行时权限组：表的增删改查、序列与函数执行，无 DDL、TRUNCATE、触发器管理。
-- dtros_api、dtros_worker LOGIN，分别供 API 与 Worker 进程登录，便于单独轮换密码、限制连接数与审计。

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'dtros_owner') THEN
        CREATE ROLE dtros_owner NOLOGIN;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'dtros_app') THEN
        CREATE ROLE dtros_app NOLOGIN;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'dtros_migrate') THEN
        CREATE ROLE dtros_migrate LOGIN;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'dtros_api') THEN
        CREATE ROLE dtros_api LOGIN;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'dtros_worker') THEN
        CREATE ROLE dtros_worker LOGIN;
    END IF;
END
$$;

-- 运行角色不得继承属主或迁移权限；登录角色都不是超级用户，也不能建库建角色或绕过行级安全。
ALTER ROLE dtros_owner NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
ALTER ROLE dtros_app NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
ALTER ROLE dtros_migrate NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
ALTER ROLE dtros_api NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
ALTER ROLE dtros_worker NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
GRANT dtros_owner TO dtros_migrate;
GRANT dtros_app TO dtros_api, dtros_worker;
-- 迁移角色登录后以属主身份建对象，新对象归 dtros_owner 所有。
ALTER ROLE dtros_migrate SET role = 'dtros_owner';

-- 库级：只有登录角色可连接，任何角色都不能建临时表。
DO $$
BEGIN
    EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO dtros_migrate, dtros_api, dtros_worker', current_database());
END
$$;

-- 模式归属主，PUBLIC 不能在其中建对象。
ALTER SCHEMA public OWNER TO dtros_owner;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO dtros_app;

-- 已有对象（例如由旧部署的超级用户建立）转给属主。修改表属主会连带其索引与所属序列。
DO $$
DECLARE
    r record;
BEGIN
    FOR r IN
        SELECT c.oid::regclass AS name, c.relkind
        FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p', 'v', 'm', 'f')
          AND c.relowner <> 'dtros_owner'::regrole
          AND NOT EXISTS (SELECT FROM pg_depend d WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e')
    LOOP
        EXECUTE format(CASE r.relkind WHEN 'v' THEN 'ALTER VIEW %s OWNER TO dtros_owner'
            WHEN 'm' THEN 'ALTER MATERIALIZED VIEW %s OWNER TO dtros_owner'
            WHEN 'f' THEN 'ALTER FOREIGN TABLE %s OWNER TO dtros_owner'
            ELSE 'ALTER TABLE %s OWNER TO dtros_owner' END, r.name);
    END LOOP;
    -- 不属于任何列的独立序列。
    FOR r IN
        SELECT c.oid::regclass AS name, c.relkind
        FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE n.nspname = 'public' AND c.relkind = 'S' AND c.relowner <> 'dtros_owner'::regrole
          AND NOT EXISTS (SELECT FROM pg_depend d WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype IN ('a', 'i', 'e'))
    LOOP
        EXECUTE format('ALTER SEQUENCE %s OWNER TO dtros_owner', r.name);
    END LOOP;
    FOR r IN
        SELECT p.oid::regprocedure AS name, p.prokind
        FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
        WHERE n.nspname = 'public' AND p.proowner <> 'dtros_owner'::regrole
          AND NOT EXISTS (SELECT FROM pg_depend d WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e')
    LOOP
        EXECUTE format(CASE r.prokind WHEN 'p' THEN 'ALTER PROCEDURE %s OWNER TO dtros_owner' ELSE 'ALTER ROUTINE %s OWNER TO dtros_owner' END, r.name);
    END LOOP;
    -- 独立类型（枚举、域等）；表的行类型随表变更。
    FOR r IN
        SELECT t.oid::regtype AS name, t.typtype
        FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
        WHERE n.nspname = 'public' AND t.typowner <> 'dtros_owner'::regrole
          AND t.typtype IN ('e', 'd', 'r', 'm') AND t.typrelid = 0
          AND NOT EXISTS (SELECT FROM pg_depend d WHERE d.classid = 'pg_type'::regclass AND d.objid = t.oid AND d.deptype IN ('e', 'i'))
    LOOP
        EXECUTE format(CASE r.typtype WHEN 'd' THEN 'ALTER DOMAIN %s OWNER TO dtros_owner' ELSE 'ALTER TYPE %s OWNER TO dtros_owner' END, r.name);
    END LOOP;
END
$$;

-- 运行时权限：现有对象与属主今后新建的对象。
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO dtros_app;
GRANT USAGE, SELECT, UPDATE ON ALL SEQUENCES IN SCHEMA public TO dtros_app;
REVOKE EXECUTE ON ALL FUNCTIONS IN SCHEMA public FROM PUBLIC;
GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO dtros_app;
ALTER DEFAULT PRIVILEGES FOR ROLE dtros_owner IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO dtros_app;
ALTER DEFAULT PRIVILEGES FOR ROLE dtros_owner IN SCHEMA public GRANT USAGE, SELECT, UPDATE ON SEQUENCES TO dtros_app;
ALTER DEFAULT PRIVILEGES FOR ROLE dtros_owner REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC;
ALTER DEFAULT PRIVILEGES FOR ROLE dtros_owner IN SCHEMA public GRANT EXECUTE ON FUNCTIONS TO dtros_app;

-- 迁移版本表只给运行角色读：运行角色不能篡改迁移记录。首次部署时该表在迁移后才出现，因此迁移后需再执行本文件。
DO $$
BEGIN
    IF to_regclass('public.goose_db_version') IS NOT NULL THEN
        REVOKE INSERT, UPDATE, DELETE ON public.goose_db_version FROM dtros_app;
    END IF;
END
$$;
