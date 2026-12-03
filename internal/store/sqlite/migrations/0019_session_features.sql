-- Historial de pares sesión/feature: sessions.feature_id es sólo el enlace actual.
CREATE TABLE session_features (
  session_id TEXT NOT NULL,
  feature_id TEXT NOT NULL,
  linked_at  INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (session_id, feature_id)
);
CREATE INDEX session_features_feature ON session_features(feature_id);
INSERT OR IGNORE INTO session_features (session_id, feature_id, linked_at)
  SELECT session_id, feature_id, updated_at FROM sessions WHERE feature_id<>'';
