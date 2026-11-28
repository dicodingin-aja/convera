-- OTP verifikasi email setelah register. Kode 6 digit di-hash SHA-256 sebelum disimpan.
-- Satu baris aktif per email pada satu waktu: INSERT mengganti baris lama (upsert per email).

-- +goose Up
CREATE TABLE email_otps (
  id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  code_hash   bytea       NOT NULL,
  expires_at  timestamptz NOT NULL,
  attempts    int         NOT NULL DEFAULT 0,
  used_at     timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now()
);
-- Satu OTP aktif per user. Bila register ulang atau kirim ulang, baris lama ditimpa.
CREATE UNIQUE INDEX email_otps_user_key ON email_otps (user_id) WHERE used_at IS NULL;
CREATE INDEX email_otps_expires_idx ON email_otps (expires_at);

-- Status akun: tambah 'pending' untuk akun yang belum verifikasi OTP.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_status_check;
ALTER TABLE users ADD CONSTRAINT users_status_check
  CHECK (status IN ('active', 'suspended', 'pending'));

-- +goose Down
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_status_check;
ALTER TABLE users ADD CONSTRAINT users_status_check
  CHECK (status IN ('active', 'suspended'));
DROP TABLE IF EXISTS email_otps;
