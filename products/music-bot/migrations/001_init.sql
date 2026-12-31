-- Music bot per-instance state. Central archive tables live in the
-- central music-archive service, never in the customer bot database.
CREATE TABLE private_tracks (
  id text PRIMARY KEY,
  instance_id text NOT NULL,
  title text NOT NULL, artist text NOT NULL, album text, genre text,
  lyrics text, duration_sec int, qualities int[] NOT NULL DEFAULT '{128}',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE favorites (
  instance_id text NOT NULL, user_id bigint NOT NULL, track_id text NOT NULL,
  PRIMARY KEY (instance_id, user_id, track_id)
);
CREATE TABLE playlists (
  id text PRIMARY KEY, instance_id text NOT NULL, user_id bigint NOT NULL,
  name text NOT NULL, track_ids text[] NOT NULL DEFAULT '{}'
);
CREATE TABLE artist_follows (
  instance_id text NOT NULL, user_id bigint NOT NULL, artist text NOT NULL,
  PRIMARY KEY (instance_id, user_id, artist)
);
CREATE TABLE usage_daily (
  instance_id text NOT NULL, day date NOT NULL,
  searches int NOT NULL DEFAULT 0, deliveries int NOT NULL DEFAULT 0,
  PRIMARY KEY (instance_id, day)
);
CREATE TABLE file_id_cache (
  instance_id text NOT NULL, track_id text NOT NULL, quality int NOT NULL,
  file_id text NOT NULL, PRIMARY KEY (instance_id, track_id, quality)
);
CREATE TABLE search_log (
  instance_id text NOT NULL, query text NOT NULL, results int NOT NULL,
  at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE bot_settings (
  instance_id text PRIMARY KEY, welcome_fa text, welcome_en text,
  default_lang text NOT NULL DEFAULT 'fa', default_quality int NOT NULL DEFAULT 128,
  ads_approved boolean NOT NULL DEFAULT false
);
-- Forced RLS per instance on every table (pattern as existing products).
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['private_tracks','favorites','playlists','artist_follows',
    'usage_daily','file_id_cache','search_log','bot_settings'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant ON %I USING (instance_id = current_setting(''app.instance_id''))', t);
  END LOOP;
END $$;
