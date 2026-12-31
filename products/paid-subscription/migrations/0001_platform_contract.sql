-- platform contract (kit/platformwiring group A/B): forced RLS tenant table.
CREATE OR REPLACE FUNCTION app_current_instance() RETURNS text
  LANGUAGE sql STABLE AS $$ SELECT current_setting('app.instance_id', true) $$;
CREATE TABLE IF NOT EXISTS app_instance_state (
  instance_id text NOT NULL,
  id text NOT NULL,
  payload jsonb NOT NULL DEFAULT '{}',
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (instance_id, id)
);
ALTER TABLE app_instance_state ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_instance_state FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON app_instance_state;
CREATE POLICY tenant_isolation ON app_instance_state
  USING (instance_id = current_setting('app.instance_id', true))
  WITH CHECK (instance_id = current_setting('app.instance_id', true));
