CREATE TABLE admin_session (
  session_id          VARBINARY(16) NOT NULL,
  owner_id            BIGINT        NOT NULL,
  created_at          DATETIME(6)   NOT NULL,
  last_activity_at    DATETIME(6)   NOT NULL,
  idle_expires_at     DATETIME(6)   NOT NULL,
  absolute_expires_at DATETIME(6)   NOT NULL,
  revoked_at          DATETIME(6)   NULL,
  cleanup_at DATETIME(6) GENERATED ALWAYS AS (
    LEAST(idle_expires_at, absolute_expires_at, COALESCE(revoked_at, absolute_expires_at))
  ) STORED,
  PRIMARY KEY (session_id),
  KEY idx_session_owner (owner_id, revoked_at),
  KEY idx_session_cleanup (cleanup_at, session_id),
  CONSTRAINT fk_session_owner FOREIGN KEY (owner_id) REFERENCES admin_user (id),
  CONSTRAINT chk_session_id CHECK (OCTET_LENGTH(session_id) = 16),
  CONSTRAINT chk_session_activity CHECK (
    created_at <= last_activity_at AND last_activity_at < idle_expires_at
    AND last_activity_at < absolute_expires_at
  ),
  CONSTRAINT chk_session_revocation CHECK (revoked_at IS NULL OR revoked_at >= created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE admin_refresh_token (
  digest      VARBINARY(32) NOT NULL,
  session_id  VARBINARY(16) NOT NULL,
  issued_at   DATETIME(6)   NOT NULL,
  consumed_at DATETIME(6)   NULL,
  -- MySQL unique indexes allow multiple NULLs for the consumed history.
  current_slot TINYINT GENERATED ALWAYS AS (IF(consumed_at IS NULL, 1, NULL)) STORED,
  PRIMARY KEY (digest),
  UNIQUE KEY uk_refresh_current (session_id, current_slot),
  CONSTRAINT fk_refresh_session FOREIGN KEY (session_id) REFERENCES admin_session (session_id),
  CONSTRAINT chk_refresh_digest CHECK (OCTET_LENGTH(digest) = 32),
  CONSTRAINT chk_refresh_consumption CHECK (consumed_at IS NULL OR consumed_at >= issued_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
