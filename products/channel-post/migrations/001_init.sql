-- channel-post production schema (Postgres + forced RLS, kit/pgstore pattern).
-- Every table carries instance_id; the app role sees only its own instance
-- via the app.instance_id GUC. A connection without identity sees zero rows.
-- v1 runtime uses the in-memory/snapshot store behind the same interface;
-- this schema is the production adapter contract.

CREATE TABLE IF NOT EXISTS cp_channels (
  id text NOT NULL, instance_id text NOT NULL, chat_id bigint NOT NULL,
  title text NOT NULL, username text, kind text NOT NULL DEFAULT 'channel',
  state text NOT NULL DEFAULT 'ok', can_post boolean NOT NULL DEFAULT false,
  can_delete boolean NOT NULL DEFAULT false, timezone text NOT NULL DEFAULT 'Asia/Tehran',
  signature text, ads_opt_in boolean NOT NULL DEFAULT false,
  member_count int, added_by bigint NOT NULL,
  created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
  PRIMARY KEY (instance_id, id), UNIQUE (instance_id, chat_id)
);
CREATE TABLE IF NOT EXISTS cp_admins (
  instance_id text NOT NULL, telegram_id bigint NOT NULL,
  is_owner boolean NOT NULL DEFAULT false, perms jsonb NOT NULL DEFAULT '{}',
  lang text NOT NULL DEFAULT 'fa', created_at timestamptz NOT NULL,
  PRIMARY KEY (instance_id, telegram_id)
);
CREATE TABLE IF NOT EXISTS cp_contents (
  id text NOT NULL, instance_id text NOT NULL, text text NOT NULL DEFAULT '',
  media jsonb NOT NULL DEFAULT '[]', buttons jsonb NOT NULL DEFAULT '[]',
  protect_content boolean NOT NULL DEFAULT false, silent boolean NOT NULL DEFAULT false,
  created_by bigint NOT NULL, created_at timestamptz NOT NULL,
  PRIMARY KEY (instance_id, id)
);
CREATE TABLE IF NOT EXISTS cp_templates (
  id text NOT NULL, instance_id text NOT NULL, name text NOT NULL,
  content_id text NOT NULL, created_by bigint NOT NULL,
  created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
  PRIMARY KEY (instance_id, id)
);
CREATE TABLE IF NOT EXISTS cp_publications (
  id text NOT NULL, instance_id text NOT NULL, content_id text NOT NULL,
  template_id text, source text NOT NULL, state text NOT NULL,
  scheduled_at timestamptz, delete_after_sec bigint NOT NULL DEFAULT 0,
  idempotency_key text NOT NULL, created_by bigint NOT NULL, created_at timestamptz NOT NULL,
  PRIMARY KEY (instance_id, id), UNIQUE (instance_id, idempotency_key)
);
CREATE TABLE IF NOT EXISTS cp_deliveries (
  id text NOT NULL, instance_id text NOT NULL, publication_id text NOT NULL,
  channel_id text NOT NULL, state text NOT NULL DEFAULT 'pending',
  message_ids jsonb NOT NULL DEFAULT '[]', attempts int NOT NULL DEFAULT 0,
  last_error_kind text, retry_after timestamptz, claimed_at timestamptz,
  sent_at timestamptz, delete_at timestamptz, deleted_at timestamptz,
  PRIMARY KEY (instance_id, id), UNIQUE (instance_id, publication_id, channel_id)
);
CREATE INDEX IF NOT EXISTS cp_deliveries_due ON cp_deliveries (instance_id, state, retry_after);
CREATE TABLE IF NOT EXISTS cp_recurrences (
  id text NOT NULL, instance_id text NOT NULL, template_id text NOT NULL,
  channel_ids jsonb NOT NULL, rule jsonb NOT NULL, delete_after_sec bigint NOT NULL DEFAULT 0,
  next_run_at timestamptz NOT NULL, last_run_at timestamptz, runs_done int NOT NULL DEFAULT 0,
  state text NOT NULL DEFAULT 'active', created_by bigint NOT NULL, created_at timestamptz NOT NULL,
  PRIMARY KEY (instance_id, id)
);
CREATE TABLE IF NOT EXISTS cp_ad_placements (
  id text NOT NULL, instance_id text NOT NULL, campaign_id text NOT NULL,
  channel_id text NOT NULL, kind text NOT NULL DEFAULT 'button',
  button_text text NOT NULL, button_url text NOT NULL, state text NOT NULL DEFAULT 'proposed',
  decided_by bigint, decided_at timestamptz, created_at timestamptz NOT NULL,
  PRIMARY KEY (instance_id, id)
);
-- Anonymous inbox: sender stored ONLY as a salted hash + internal reply route.
CREATE TABLE IF NOT EXISTS cp_inbox (
  id text NOT NULL, instance_id text NOT NULL, sender_hash text NOT NULL,
  text text NOT NULL DEFAULT '', media jsonb NOT NULL DEFAULT '[]',
  state text NOT NULL DEFAULT 'new', reply_text text,
  created_at timestamptz NOT NULL, replied_at timestamptz,
  PRIMARY KEY (instance_id, id)
);
CREATE TABLE IF NOT EXISTS cp_inbox_routes (
  instance_id text NOT NULL, sender_hash text NOT NULL, chat_id bigint NOT NULL,
  blocked boolean NOT NULL DEFAULT false, PRIMARY KEY (instance_id, sender_hash)
);
CREATE TABLE IF NOT EXISTS cp_settings (
  instance_id text PRIMARY KEY, lang text NOT NULL DEFAULT 'fa',
  timezone text NOT NULL DEFAULT 'Asia/Tehran', signature text,
  inbox_enabled boolean NOT NULL DEFAULT true, inbox_code text NOT NULL,
  missed_policy text NOT NULL DEFAULT 'send_late_6h',
  premium_emoji boolean NOT NULL DEFAULT false, updated_at timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS cp_clicks (
  instance_id text NOT NULL, delivery_id text NOT NULL, button_key text NOT NULL,
  telegram_id bigint NOT NULL, at timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS cp_audit (
  instance_id text NOT NULL, actor bigint NOT NULL, action text NOT NULL,
  target text NOT NULL DEFAULT '', at timestamptz NOT NULL
);

-- Forced RLS on every table: identity comes from app.instance_id.
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['cp_channels','cp_admins','cp_contents','cp_templates',
    'cp_publications','cp_deliveries','cp_recurrences','cp_ad_placements',
    'cp_inbox','cp_inbox_routes','cp_settings','cp_clicks','cp_audit']
  LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('DROP POLICY IF EXISTS cp_isolation ON %I', t);
    EXECUTE format(
      'CREATE POLICY cp_isolation ON %I USING (instance_id = current_setting(''app.instance_id'', true)) '
      'WITH CHECK (instance_id = current_setting(''app.instance_id'', true))', t);
  END LOOP;
END $$;
